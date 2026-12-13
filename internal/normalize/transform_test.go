// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize

import (
	"math"
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

func TestTemperatureUnit(t *testing.T) {
	reading := promutil.Series{Name: "temp", Labels: map[string]string{"idx": "1"}, Value: 950}
	tr := []Transform{
		{Scale: ptr(0.1)},
		{TemperatureUnitMetric: "units", FahrenheitValue: "0"},
	}
	run := func(units ...promutil.Series) (float64, error) {
		v, _, err := applyTransforms(reading.Value, map[string]string{}, reading, tr, indexRaw(append([]promutil.Series{reading}, units...)))
		return v, err
	}

	// Scalar unit setting (no index labels) applies to every row.
	v, err := run(promutil.Series{Name: "units", Labels: map[string]string{}, Value: 0})
	if err != nil || math.Abs(v-35) > 1e-9 {
		t.Fatalf("95.0 F: got %v err=%v, want 35 C", v, err)
	}
	v, err = run(promutil.Series{Name: "units", Labels: map[string]string{}, Value: 1})
	if err != nil || math.Abs(v-95) > 1e-9 {
		t.Fatalf("celsius left alone: got %v err=%v", v, err)
	}
	// A per-row unit column is matched on the shared index.
	v, err = run(
		promutil.Series{Name: "units", Labels: map[string]string{"idx": "2"}, Value: 1},
		promutil.Series{Name: "units", Labels: map[string]string{"idx": "1"}, Value: 0},
	)
	if err != nil || math.Abs(v-35) > 1e-9 {
		t.Fatalf("per-row unit: got %v err=%v", v, err)
	}
	// Unknown unit: the series is dropped, not guessed.
	if _, err := run(); err == nil {
		t.Fatal("missing unit row did not drop the series")
	}
}

func TestLabelFallback(t *testing.T) {
	src := promutil.Series{Name: "reading", Labels: map[string]string{"idx": "2", "loc": ""}}
	peer := promutil.Series{Name: "locale_info", Labels: map[string]string{"idx": "2", "locale": "cpu"}}
	other := promutil.Series{Name: "locale_info", Labels: map[string]string{"idx": "3", "locale": "memory"}}
	idx := indexRaw([]promutil.Series{other, peer})
	enums := EnumTables{"loc": {"cpu": "CPU"}}
	fb := LabelFallback{Metric: "locale_info", Label: "locale", Enum: "loc", Template: "{id:02}-{value}"}

	got, ok := labelFallback(src, fb, map[string]string{"id": "2"}, idx, enums)
	if !ok || got != "02-CPU" {
		t.Fatalf("got %q ok=%v, want 02-CPU", got, ok)
	}
	got, ok = labelFallback(src, LabelFallback{Metric: "locale_info", Label: "locale"}, nil, idx, nil)
	if !ok || got != "cpu" {
		t.Fatalf("default template: got %q ok=%v", got, ok)
	}
	// A non-numeric label is not padded.
	got, _ = labelFallback(src, fb, map[string]string{"id": "x"}, idx, enums)
	if got != "x-CPU" {
		t.Fatalf("non-numeric pad: got %q", got)
	}
	if _, ok := labelFallback(src, LabelFallback{Metric: "absent"}, nil, idx, nil); ok {
		t.Fatal("fallback without a peer filled the label")
	}
}

func TestValidateSources(t *testing.T) {
	two := 2
	bad := [][]Source{
		{{Metric: "m", Transforms: []Transform{{TemperatureUnitMetric: "u"}}}},
		{{Metric: "m", Transforms: []Transform{{DecimalDigitsDefault: &two}}}},
		{{Metric: "m", LabelFallbacks: map[string]LabelFallback{"name": {Label: "x"}}}},
		{{Metric: "m", Transforms: []Transform{{FahrenheitValue: "2"}}}},
		{{Metric: "m", Transforms: []Transform{{DecimalDigitsMetric: "d", DecimalDigitsDefault: intPtr(10)}}}},
		{{Metric: "m", Transforms: []Transform{{DecimalDigitsMetric: "d", DecimalDigitsDefault: intPtr(-1)}}}},
	}
	for i, srcs := range bad {
		if validateSources(srcs) == nil {
			t.Fatalf("case %d accepted", i)
		}
	}
	ok := []Source{{Metric: "m", Transforms: []Transform{{TemperatureUnitMetric: "u", FahrenheitValue: "2"}}}}
	if err := validateSources(ok); err != nil {
		t.Fatal(err)
	}
}

func ptr(v float64) *float64 { return &v }

func intPtr(v int) *int { return &v }

func TestDecimalDigits(t *testing.T) {
	reading := promutil.Series{Name: "value", Labels: map[string]string{"outlet": "1", "type": "1"}, Value: 3170}
	digits := func(outlet string, v float64) promutil.Series {
		return promutil.Series{Name: "digits", Labels: map[string]string{"outlet": outlet, "type": "1"}, Value: v}
	}
	cases := []struct {
		name    string
		tr      Transform
		peers   []promutil.Series
		want    float64
		dropped bool
	}{
		{"matching row", Transform{DecimalDigitsMetric: "digits"}, []promutil.Series{digits("2", 1), digits("1", 3)}, 3.17, false},
		{"zero digits", Transform{DecimalDigitsMetric: "digits"}, []promutil.Series{digits("1", 0)}, 3170, false},
		{"row for another index only, default", Transform{DecimalDigitsMetric: "digits", DecimalDigitsDefault: intPtr(2)}, []promutil.Series{digits("2", 3)}, 31.7, false},
		{"missing row, default", Transform{DecimalDigitsMetric: "digits", DecimalDigitsDefault: intPtr(1)}, nil, 317, false},
		{"missing row, no default", Transform{DecimalDigitsMetric: "digits"}, nil, 0, true},
		{"negative digits", Transform{DecimalDigitsMetric: "digits", DecimalDigitsDefault: intPtr(3)}, []promutil.Series{digits("1", -1)}, 0, true},
		{"digits above 9", Transform{DecimalDigitsMetric: "digits", DecimalDigitsDefault: intPtr(3)}, []promutil.Series{digits("1", 10)}, 0, true},
		{"fractional digits", Transform{DecimalDigitsMetric: "digits", DecimalDigitsDefault: intPtr(3)}, []promutil.Series{digits("1", 1.5)}, 0, true},
		{"join_on", Transform{DecimalDigitsMetric: "digits", JoinOn: []string{"outlet"}}, []promutil.Series{
			{Name: "digits", Labels: map[string]string{"outlet": "2"}, Value: 1},
			{Name: "digits", Labels: map[string]string{"outlet": "1"}, Value: 2},
		}, 31.7, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v, _, err := applyTransforms(reading.Value, map[string]string{}, reading, []Transform{c.tr}, indexRaw(append([]promutil.Series{reading}, c.peers...)))
			if c.dropped {
				if err == nil {
					t.Fatalf("got %v, want the series dropped", v)
				}
				return
			}
			if err != nil || math.Abs(v-c.want) > 1e-9 {
				t.Fatalf("got %v err=%v, want %v", v, err, c.want)
			}
		})
	}
}

func TestValidateModelOverlays(t *testing.T) {
	bad := Mapping{Sources: []Source{{Metric: "m", Transforms: []Transform{{TemperatureUnitMetric: "u"}}}}}
	metrics := map[string]MetricDef{"x": {}}
	vendor := &Catalog{
		Metrics: metrics,
		Vendors: map[string]*VendorPack{"v": {ID: "v", Models: []ModelOverlay{{Overrides: map[string]Mapping{"x": bad}}}}},
	}
	if err := vendor.validate(); err == nil {
		t.Fatal("vendor model overlay with a bad source accepted")
	}
	global := &Catalog{
		Metrics: metrics,
		Vendors: map[string]*VendorPack{},
		Models:  map[string][]ModelOverlay{"_global": {{Overrides: map[string]Mapping{"x": bad}}}},
	}
	if err := global.validate(); err == nil {
		t.Fatal("global model overlay with a bad source accepted")
	}
}
