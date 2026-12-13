// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package scrape

import (
	"sort"
	"time"

	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

// metaMetricNames are snmp_exporter scrape stats preserved in normalized output.
var metaMetricNames = map[string]struct{}{
	"snmp_scrape_duration_seconds":      {},
	"snmp_scrape_walk_duration_seconds": {},
	"snmp_scrape_packets_sent":          {},
	"snmp_scrape_packets_retried":       {},
	"snmp_scrape_pdus_returned":         {},
}

const requestDurationMetric = "mibpool_request_duration_seconds"

// ExtractMeta returns scrape statistics emitted by snmp_exporter.
func ExtractMeta(raw []promutil.Series) []promutil.Series {
	var out []promutil.Series
	for _, s := range raw {
		if _, ok := metaMetricNames[s.Name]; ok {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return labelKey(out[i].Labels) < labelKey(out[j].Labels)
	})
	return out
}

// RequestDurationSeries records end-to-end handler time for one /snmp request.
func RequestDurationSeries(clientModule, snmpModule, vendor string, d time.Duration) promutil.Series {
	return promutil.Series{
		Name: requestDurationMetric,
		Labels: map[string]string{
			"module":      clientModule,
			"snmp_module": snmpModule,
			"vendor":      vendor,
		},
		Value: d.Seconds(),
	}
}

func labelKey(labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b string
	for _, k := range keys {
		b += k + "=" + labels[k] + "|"
	}
	return b
}

// MetaHelp returns HELP strings for scrape meta metrics appended to responses.
func MetaHelp() map[string]string {
	return map[string]string{
		"snmp_scrape_duration_seconds":      "Total SNMP time scrape took (walk and processing).",
		"snmp_scrape_walk_duration_seconds": "Time SNMP walk/bulkwalk took.",
		"snmp_scrape_packets_sent":          "Packets sent for get, bulkget, and walk; including retries.",
		"snmp_scrape_packets_retried":       "Packets retried for get, bulkget, and walk.",
		"snmp_scrape_pdus_returned":         "PDUs returned from get, bulkget, and walk.",
		requestDurationMetric:               "End-to-end /snmp request duration including discovery and normalization.",
	}
}

// AppendMeta appends scrape stats and total request duration to series.
// Meta metrics already present in series are not duplicated (normalize=false path).
func AppendMeta(series []promutil.Series, raw []promutil.Series, clientModule, snmpModule, vendor string, total time.Duration) []promutil.Series {
	present := map[string]struct{}{}
	for _, s := range series {
		if _, ok := metaMetricNames[s.Name]; ok {
			present[metaKey(s)] = struct{}{}
		}
	}
	out := append([]promutil.Series{}, series...)
	for _, s := range ExtractMeta(raw) {
		if _, ok := present[metaKey(s)]; ok {
			continue
		}
		out = append(out, s)
	}
	out = append(out, RequestDurationSeries(clientModule, snmpModule, vendor, total))
	return out
}

func metaKey(s promutil.Series) string {
	return s.Name + "|" + labelKey(s.Labels)
}
