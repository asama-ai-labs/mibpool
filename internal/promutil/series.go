// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package promutil

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

// Series is one scraped Prometheus sample.
type Series struct {
	Name   string
	Labels map[string]string
	Value  float64
}

func ParseText(r io.Reader) ([]Series, error) {
	parser := expfmt.NewTextParser(model.LegacyValidation)
	families, err := parser.TextToMetricFamilies(r)
	if err != nil {
		return nil, err
	}
	var out []Series
	for name, mf := range families {
		for _, m := range mf.GetMetric() {
			labels := map[string]string{}
			for _, lp := range m.GetLabel() {
				labels[lp.GetName()] = lp.GetValue()
			}
			switch mf.GetType() {
			case dto.MetricType_COUNTER, dto.MetricType_GAUGE, dto.MetricType_UNTYPED:
				out = append(out, Series{
					Name:   name,
					Labels: labels,
					Value:  pickValue(m),
				})
			default:
				out = append(out, Series{
					Name:   name,
					Labels: labels,
					Value:  pickValue(m),
				})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return labelKey(out[i].Labels) < labelKey(out[j].Labels)
	})
	return out, nil
}

func pickValue(m *dto.Metric) float64 {
	if m.Gauge != nil {
		return m.GetGauge().GetValue()
	}
	if m.Counter != nil {
		return m.GetCounter().GetValue()
	}
	if m.Untyped != nil {
		return m.GetUntyped().GetValue()
	}
	return 0
}

func labelKey(labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(labels[k])
		b.WriteByte('|')
	}
	return b.String()
}

func EncodeText(series []Series, help map[string]string, kinds map[string]string) ([]byte, error) {
	families := map[string]*dto.MetricFamily{}
	for _, s := range series {
		mf, ok := families[s.Name]
		if !ok {
			mf = &dto.MetricFamily{
				Name: &s.Name,
				Type: metricTypeForKind(kinds[s.Name]).Enum(),
			}
			if h := strings.TrimSpace(help[s.Name]); h != "" {
				mf.Help = &h
			}
			families[s.Name] = mf
		}
		var m *dto.Metric
		switch metricTypeForKind(kinds[s.Name]) {
		case dto.MetricType_COUNTER:
			m = &dto.Metric{Counter: &dto.Counter{Value: floatPtr(s.Value)}}
		default:
			m = &dto.Metric{Gauge: &dto.Gauge{Value: floatPtr(s.Value)}}
		}
		for _, pair := range sortedLabels(s.Labels) {
			kk, vv := pair[0], pair[1]
			m.Label = append(m.Label, &dto.LabelPair{Name: &kk, Value: &vv})
		}
		mf.Metric = append(mf.Metric, m)
	}
	names := make([]string, 0, len(families))
	for n := range families {
		names = append(names, n)
	}
	sort.Strings(names)

	var buf bytes.Buffer
	w := bufio.NewWriter(&buf)
	enc := expfmt.NewEncoder(w, expfmt.NewFormat(expfmt.TypeTextPlain))
	for _, n := range names {
		if err := enc.Encode(families[n]); err != nil {
			return nil, err
		}
	}
	if err := w.Flush(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func metricTypeForKind(kind string) dto.MetricType {
	switch strings.ToLower(kind) {
	case "counter":
		return dto.MetricType_COUNTER
	default:
		// info and gauge both export as Prometheus gauge (value 1 for info).
		return dto.MetricType_GAUGE
	}
}

func sortedLabels(labels map[string]string) [][2]string {
	out := make([][2]string, 0, len(labels))
	for k, v := range labels {
		out = append(out, [2]string{k, v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}

func floatPtr(v float64) *float64 { return &v }

// ParseFloatLabel extracts a float from a label value like " 30% of maximum".
func ParseFloatLabel(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "N/A") {
		return 0, fmt.Errorf("empty value")
	}
	if idx := strings.IndexByte(s, '%'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return strconv.ParseFloat(s, 64)
}
