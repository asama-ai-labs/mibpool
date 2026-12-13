// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize_test

import (
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/normalize"
	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

// The ups_generic, apc_ups, eaton_ups and vertiv_liebert_ups packs are checked
// against synthetic scrapes (testdata/synthetic/ups-*): walks written from the
// MIBs and replayed through snmp_exporter. They pin the pack wiring and the
// unit scaling, not device behaviour.

func upsNormalize(t *testing.T, e *normalize.Engine, vendor, dir, module string) []promutil.Series {
	t.Helper()
	return normalizeModule(t, e, vendor, module, syntheticDir+"ups-"+dir+"/"+module+".raw.prom")
}

func upsScalar(t *testing.T, series []promutil.Series, name string, want float64) {
	t.Helper()
	assertGauge(t, series, name, "", "", want)
}

func upsStatus(t *testing.T, series []promutil.Series, name, want string) {
	t.Helper()
	if n := countMetric(series, name); n != 1 {
		t.Fatalf("want 1 %s, got %d", name, n)
	}
	assertLabels(t, series, name, "", "", map[string]string{"status": want})
}

func upsCommon(t *testing.T, tel, inv []promutil.Series) {
	t.Helper()
	if n := countMetric(inv, "snmp_ups_system_info"); n != 1 {
		t.Errorf("want 1 snmp_ups_system_info, got %d", n)
	}
	for _, m := range []string{
		"snmp_ups_battery_status_info", "snmp_ups_battery_charge_percent", "snmp_ups_battery_runtime_seconds",
		"snmp_ups_battery_voltage_volts", "snmp_ups_output_status_info", "snmp_ups_output_voltage_volts",
		"snmp_ups_output_frequency_hertz", "snmp_ups_input_voltage_volts", "snmp_ups_self_test_status_info",
	} {
		if !hasMetric(tel, m) {
			t.Errorf("telemetry missing %s", m)
		}
	}
	// One series per metric and label set: the coalesced APC values must not
	// emit both the high-precision and the whole-unit reading.
	seen := map[string]bool{}
	for _, s := range tel {
		k := s.Name + "|" + s.Labels["id"]
		if seen[k] {
			t.Errorf("duplicate series %s %v", s.Name, s.Labels)
		}
		seen[k] = true
	}
}

func TestUPSGenericNormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := upsNormalize(t, e, "ups_generic", "generic", "telemetry")
	inv := upsNormalize(t, e, "ups_generic", "generic", "inventory")
	upsCommon(t, tel, inv)

	assertLabels(t, inv, "snmp_ups_system_info", "", "", map[string]string{
		"manufacturer":           "Dell", // "DELL   " trimmed and case-folded
		"model":                  "Dell UPS Rack 5600W HV",
		"firmware_version":       "01.14.0021",
		"agent_firmware_version": "Network Management Card V6.10",
		"rated_va":               "5600",
		"rated_watts":            "5040",
		"hostname":               "ups-generic-1",
	})
	upsStatus(t, tel, "snmp_ups_battery_status_info", "Low")
	upsStatus(t, tel, "snmp_ups_output_status_info", "battery")
	upsStatus(t, tel, "snmp_ups_self_test_status_info", "passed")
	upsScalar(t, tel, "snmp_ups_battery_runtime_seconds", 12*60) // minutes
	upsScalar(t, tel, "snmp_ups_battery_voltage_volts", 272.4)   // 0.1 V
	upsScalar(t, tel, "snmp_ups_battery_current_amperes", -3.5)  // 0.1 A
	upsScalar(t, tel, "snmp_ups_output_frequency_hertz", 50)     // 0.1 Hz
	upsScalar(t, tel, "snmp_ups_input_frequency_hertz", 49.9)    // line 1 only
	upsScalar(t, tel, "snmp_ups_alarms_active", 2)
	upsScalar(t, tel, "snmp_ups_on_battery_seconds", 340)
	assertGauge(t, tel, "snmp_ups_output_current_amperes", "id", "2", 6.1)
	assertGauge(t, tel, "snmp_ups_output_power_watts", "id", "3", 1050)
	assertGauge(t, tel, "snmp_ups_output_load_percent", "id", "1", 38)
	if n := countMetric(tel, "snmp_ups_output_voltage_volts"); n != 3 {
		t.Errorf("want 3 output lines, got %d", n)
	}
}

func TestUPSAPCNormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := upsNormalize(t, e, "apc_ups", "apc", "telemetry")
	inv := upsNormalize(t, e, "apc_ups", "apc", "inventory")
	upsCommon(t, tel, inv)

	assertLabels(t, inv, "snmp_ups_system_info", "", "", map[string]string{
		"manufacturer":     "APC",
		"model":            "Smart-UPS 3000 RM",
		"serial_number":    "AS1234567890",
		"firmware_version": "UPS 15.5 (ID18)", // trailing space trimmed
		"part_number":      "SMT3000RMI2U",
		"rated_va":         "3000", // upsAdvOutputKVACapacity is kVA
	})
	upsStatus(t, tel, "snmp_ups_battery_status_info", "Low")
	upsStatus(t, tel, "snmp_ups_output_status_info", "trim")
	upsStatus(t, tel, "snmp_ups_self_test_status_info", "failed")
	// High precision wins over upsAdv* when both are present...
	assertGauge(t, tel, "snmp_ups_input_voltage_volts", "id", "1", 238.1)
	upsScalar(t, tel, "snmp_ups_battery_charge_percent", 87.3)
	upsScalar(t, tel, "snmp_ups_battery_temperature_celsius", 26.3)
	upsScalar(t, tel, "snmp_ups_load_percent", 52.3)
	assertGauge(t, tel, "snmp_ups_output_current_amperes", "id", "1", 6.4)
	// ...and upsAdvOutputVoltage fills in when upsHighPrecOutputVoltage is absent.
	assertGauge(t, tel, "snmp_ups_output_voltage_volts", "id", "1", 230)
	upsScalar(t, tel, "snmp_ups_battery_runtime_seconds", 1620) // TimeTicks
	upsScalar(t, tel, "snmp_ups_battery_replace_needed", 1)
	assertGauge(t, tel, "snmp_ups_output_power_watts", "id", "1", 1380)
}

func TestUPSEatonNormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := upsNormalize(t, e, "eaton_ups", "eaton", "telemetry")
	inv := upsNormalize(t, e, "eaton_ups", "eaton", "inventory")
	upsCommon(t, tel, inv)

	assertLabels(t, inv, "snmp_ups_system_info", "", "", map[string]string{
		"manufacturer":     "Eaton",
		"model":            "Eaton 93PM 30kW",
		"serial_number":    "GA123A0001",
		"firmware_version": "INV: 2.04",
		"part_number":      "93PM30-1234",
		"rated_watts":      "30000",
	})
	upsStatus(t, tel, "snmp_ups_battery_status_info", "Fault") // checkBattery(8)
	upsStatus(t, tel, "snmp_ups_output_status_info", "eco")    // highEfficiencyMode(10)
	upsStatus(t, tel, "snmp_ups_self_test_status_info", "failed")
	upsScalar(t, tel, "snmp_ups_battery_replace_needed", 1) // xupsBatteryAged yes(1)
	upsScalar(t, tel, "snmp_ups_battery_runtime_seconds", 1520)
	upsScalar(t, tel, "snmp_ups_input_frequency_hertz", 50.1)
	upsScalar(t, tel, "snmp_ups_alarms_active", 3)
	upsScalar(t, tel, "snmp_ups_load_percent", 42)
	upsScalar(t, tel, "snmp_ups_ambient_temperature_celsius", 24)
	assertGauge(t, tel, "snmp_ups_input_power_watts", "id", "3", 4300)
	assertGauge(t, tel, "snmp_ups_output_load_percent", "id", "3", 44)
	assertGauge(t, tel, "snmp_ups_bypass_voltage_volts", "id", "2", 229)
}

func TestUPSLiebertNormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := upsNormalize(t, e, "vertiv_liebert_ups", "vertiv_liebert", "telemetry")
	inv := upsNormalize(t, e, "vertiv_liebert_ups", "vertiv_liebert", "inventory")
	upsCommon(t, tel, inv)

	// Nameplate from the output-to-load measurement point only.
	assertLabels(t, inv, "snmp_ups_system_info", "", "", map[string]string{
		"manufacturer":           "Vertiv",
		"model":                  "GXT5-3000IRT2UXL",
		"serial_number":          "2440000001AFNC3",
		"agent_firmware_version": "1.9.2.0",
		"rated_va":               "3000",
		"rated_watts":            "2700",
	})
	assertAbsentLabel(t, inv, "snmp_ups_system_info", "point")
	upsStatus(t, tel, "snmp_ups_battery_status_info", "Low")
	upsStatus(t, tel, "snmp_ups_output_status_info", "battery")
	upsStatus(t, tel, "snmp_ups_self_test_status_info", "failed")
	upsScalar(t, tel, "snmp_ups_battery_runtime_seconds", 25*60) // minutes
	upsScalar(t, tel, "snmp_ups_battery_voltage_volts", 48)      // DC point = battery
	upsScalar(t, tel, "snmp_ups_battery_temperature_celsius", 24)
	upsScalar(t, tel, "snmp_ups_ambient_temperature_celsius", 22)
	upsScalar(t, tel, "snmp_ups_load_percent", 41.2) // 0.1 percent
	upsScalar(t, tel, "snmp_ups_alarms_active", 4)
	// Rows are split by measurement point: input (0 V on battery), output, bypass.
	assertGauge(t, tel, "snmp_ups_input_voltage_volts", "id", "1", 0)
	assertGauge(t, tel, "snmp_ups_output_voltage_volts", "id", "1", 230)
	assertGauge(t, tel, "snmp_ups_output_power_watts", "id", "1", 1120)
	upsScalar(t, tel, "snmp_ups_output_frequency_hertz", 50)
	for _, m := range []string{"snmp_ups_input_voltage_volts", "snmp_ups_output_voltage_volts", "snmp_ups_bypass_voltage_volts"} {
		if n := countMetric(tel, m); n != 1 {
			t.Errorf("want 1 %s, got %d", m, n)
		}
	}
}

// UPS packs must only claim UPS product sysObjectIDs, and shared enterprises
// rely on requires_oid to keep PDUs out.
func TestUPSVendorCandidates(t *testing.T) {
	c := loadCatalog(t)
	index := func(cands []string, id string) int {
		for i, c := range cands {
			if c == id {
				return i
			}
		}
		return -1
	}
	cases := []struct {
		oid, first string
	}{
		{"1.3.6.1.4.1.318.1.3.27", "apc_ups"},
		{"1.3.6.1.4.1.318.1.3.2.15", "apc_ups"},
		{"1.3.6.1.4.1.534.1", "eaton_ups"},
		{"1.3.6.1.4.1.705.1", "eaton_ups"},
	}
	for _, tc := range cases {
		cands := c.VendorCandidates(tc.oid)
		if len(cands) == 0 || cands[0] != tc.first {
			t.Errorf("%s: candidates %v, want %s first", tc.oid, cands, tc.first)
		}
	}
	// APC rack PDU (318.1.3.4.x): apc_ups is not a candidate at all.
	if i := index(c.VendorCandidates("1.3.6.1.4.1.318.1.3.4.6"), "apc_ups"); i >= 0 {
		t.Errorf("apc_ups claims the APC rack PDU sysObjectID")
	}
	// Liebert: lgpPwr pack before the UPS-MIB fallback.
	cands := c.VendorCandidates("1.3.6.1.4.1.476.1.42")
	if l, g := index(cands, "vertiv_liebert_ups"), index(cands, "ups_generic"); l < 0 || g < 0 || l > g {
		t.Errorf("476.1.42 candidates %v: want vertiv_liebert_ups before ups_generic", cands)
	}
	// Dell UPS cards: no vendor pack, the fallback is a candidate.
	if index(c.VendorCandidates("1.3.6.1.4.1.674.10902.2"), "ups_generic") < 0 {
		t.Errorf("ups_generic is not a fallback candidate for Dell UPS")
	}
	p := c.Vendors["ups_generic"].Profile
	if p.Fallback == 0 || p.RequiresOID != "1.3.6.1.2.1.33.1" {
		t.Errorf("ups_generic profile: fallback=%d requires_oid=%q", p.Fallback, p.RequiresOID)
	}
}
