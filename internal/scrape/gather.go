// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package scrape

import (
	"context"
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/snmp_exporter/collector"
	"github.com/prometheus/snmp_exporter/config"

	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

func Gather(ctx context.Context, target, authName string, auth *config.Auth, modules []*collector.NamedModule, logger *slog.Logger, metrics collector.Metrics, concurrency int) ([]promutil.Series, error) {
	reg := prometheus.NewRegistry()
	c := collector.New(ctx, target, authName, "", "", auth, modules, logger, metrics, concurrency, false)
	reg.MustRegister(c)
	mfs, err := reg.Gather()
	if err != nil {
		return nil, err
	}
	return familiesToSeries(mfs), nil
}

func familiesToSeries(mfs []*dto.MetricFamily) []promutil.Series {
	var out []promutil.Series
	for _, mf := range mfs {
		name := mf.GetName()
		for _, m := range mf.GetMetric() {
			labels := map[string]string{}
			for _, lp := range m.GetLabel() {
				labels[lp.GetName()] = lp.GetValue()
			}
			val := 0.0
			if m.Gauge != nil {
				val = m.GetGauge().GetValue()
			} else if m.Counter != nil {
				val = m.GetCounter().GetValue()
			} else if m.Untyped != nil {
				val = m.GetUntyped().GetValue()
			}
			out = append(out, promutil.Series{Name: name, Labels: labels, Value: val})
		}
	}
	return out
}

func NewMetrics() collector.Metrics {
	return collector.Metrics{
		SNMPCollectionDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{Name: "snmp_collection_duration_seconds", Help: "SNMP module scrape duration."},
			[]string{"module"},
		),
		SNMPUnexpectedPduType: prometheus.NewCounter(
			prometheus.CounterOpts{Name: "snmp_unexpected_pdu_type_total", Help: "Unexpected Go types in a PDU."},
		),
		SNMPDuration: prometheus.NewHistogram(
			prometheus.HistogramOpts{Name: "snmp_packet_duration_seconds", Help: "SNMP packet latency."},
		),
		SNMPPackets: prometheus.NewCounter(
			prometheus.CounterOpts{Name: "snmp_packets_total", Help: "SNMP packets sent."},
		),
		SNMPRetries: prometheus.NewCounter(
			prometheus.CounterOpts{Name: "snmp_retries_total", Help: "SNMP retries."},
		),
		SNMPInflight: prometheus.NewGauge(
			prometheus.GaugeOpts{Name: "snmp_inflight", Help: "Inflight SNMP scrapes."},
		),
	}
}
