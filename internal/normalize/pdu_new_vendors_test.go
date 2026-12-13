// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize_test

import (
	"math"
	"slices"
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/normalize"
	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

// The apc_pdu, eaton_pdu and vertiv_liebert_pdu packs are checked against
// synthetic scrapes (testdata/synthetic/pdu-*): walks written from the MIBs and
// replayed through snmp_exporter. They pin the pack wiring, not device behaviour.

func pduvNormalize(t *testing.T, e *normalize.Engine, vendor, module string) []promutil.Series {
	t.Helper()
	return normalizeModule(t, e, vendor, module, syntheticDir+"pdu-"+vendor+"/"+module+".raw.prom")
}

// pduvFind returns the first series of name whose labels include all of want.
func pduvFind(series []promutil.Series, name string, want map[string]string) (promutil.Series, bool) {
	for _, s := range series {
		if s.Name != name {
			continue
		}
		ok := true
		for k, v := range want {
			if s.Labels[k] != v {
				ok = false
				break
			}
		}
		if ok {
			return s, true
		}
	}
	return promutil.Series{}, false
}

func pduvValue(t *testing.T, series []promutil.Series, name string, sel map[string]string, want float64) {
	t.Helper()
	s, ok := pduvFind(series, name, sel)
	if !ok {
		t.Errorf("%s%v missing", name, sel)
		return
	}
	if math.Abs(s.Value-want) > 1e-6 {
		t.Errorf("%s%v = %v, want %v", name, sel, s.Value, want)
	}
}

func pduvLabels(t *testing.T, series []promutil.Series, name string, sel, want map[string]string) {
	t.Helper()
	s, ok := pduvFind(series, name, sel)
	if !ok {
		t.Errorf("%s%v missing", name, sel)
		return
	}
	for k, v := range want {
		if s.Labels[k] != v {
			t.Errorf("%s%v label %s = %q, want %q (all: %v)", name, sel, k, s.Labels[k], v, s.Labels)
		}
	}
}

func pduvCount(t *testing.T, series []promutil.Series, name string, want int) {
	t.Helper()
	if n := countMetric(series, name); n != want {
		t.Errorf("%s: %d series, want %d", name, n, want)
	}
}

func TestAPCPDUNormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := pduvNormalize(t, e, "apc_pdu", "telemetry")
	inv := pduvNormalize(t, e, "apc_pdu", "inventory")

	// Two linked PDUs; pdu_id is the rPDU2 module number.
	pduvCount(t, inv, "snmp_pdu_system_info", 2)
	pduvLabels(t, inv, "snmp_pdu_system_info", map[string]string{"pdu_id": "1"}, map[string]string{
		"manufacturer": "APC", "model": "AP8659", "serial_number": "5A1234E00001",
		"firmware_version": "v6.9.6", "hw_rev": "02", "hostname": "rack-a1-pdu1", "rated_amps": "16",
	})
	// Single phase is named; three phase stays unset (wye or delta is unknown).
	pduvLabels(t, inv, "snmp_pdu_inlet_info", map[string]string{"pdu_id": "2"}, map[string]string{"input_type": "single_phase"})
	if s, ok := pduvFind(inv, "snmp_pdu_inlet_info", map[string]string{"pdu_id": "1"}); !ok || s.Labels["input_type"] != "" {
		t.Errorf("pdu 1 inlet_info: %v ok=%v, want no input_type", s.Labels, ok)
	}
	pduvCount(t, inv, "snmp_pdu_phase_info", 4)
	pduvLabels(t, inv, "snmp_pdu_phase_info", map[string]string{"pdu_id": "1", "id": "3"}, map[string]string{"name": "L3", "inlet_id": "1", "rated_amps": "16"})
	pduvLabels(t, inv, "snmp_pdu_breaker_info", map[string]string{"pdu_id": "1", "id": "4"}, map[string]string{"phase_id": "2", "rated_amps": "16", "name": "Bank 4"})
	pduvLabels(t, inv, "snmp_pdu_outlet_info", map[string]string{"pdu_id": "1", "id": "2"}, map[string]string{"name": "web02", "phase_id": "2", "breaker_id": "3", "switchable": "true"})
	assertAbsentLabel(t, inv, "snmp_pdu_inlet_info", "num_phases")
	// Probe 1 is temperature+humidity, probe 2 temperature only, probe 3 not installed.
	pduvCount(t, inv, "snmp_pdu_sensor_info", 3)
	pduvLabels(t, inv, "snmp_pdu_sensor_info", map[string]string{"id": "1", "type": "humidity"}, map[string]string{"name": "Rack inlet"})

	// 0.01 kW, 0.01 kVA, 0.01 PF, 0.1 kWh.
	pduvValue(t, tel, "snmp_pdu_inlet_power_watts", map[string]string{"pdu_id": "1", "id": "1"}, 2850)
	pduvValue(t, tel, "snmp_pdu_inlet_power_apparent_va", map[string]string{"pdu_id": "1"}, 3000)
	pduvValue(t, tel, "snmp_pdu_inlet_power_factor", map[string]string{"pdu_id": "2"}, 0.92)
	pduvValue(t, tel, "snmp_pdu_inlet_energy_kwh", map[string]string{"pdu_id": "1"}, 1234.5)
	pduvLabels(t, tel, "snmp_pdu_inlet_power_health_info", map[string]string{"pdu_id": "2"}, map[string]string{"health": "Warning"})
	// Phase: 0.1 A, V.
	pduvValue(t, tel, "snmp_pdu_phase_current_amperes", map[string]string{"pdu_id": "1", "id": "3"}, 4.5)
	pduvValue(t, tel, "snmp_pdu_phase_voltage_volts", map[string]string{"pdu_id": "1", "id": "2"}, 231)
	pduvValue(t, tel, "snmp_pdu_phase_current_amperes", map[string]string{"pdu_id": "2", "id": "1"}, 5.2)
	pduvLabels(t, tel, "snmp_pdu_phase_power_health_info", map[string]string{"pdu_id": "1", "id": "3"}, map[string]string{"health": "Warning", "inlet_id": "1"})
	pduvValue(t, tel, "snmp_pdu_breaker_current_amperes", map[string]string{"pdu_id": "1", "id": "6"}, 2.6)
	pduvLabels(t, tel, "snmp_pdu_breaker_power_health_info", map[string]string{"id": "6"}, map[string]string{"health": "Critical"})
	pduvValue(t, tel, "snmp_pdu_outlet_power_watts", map[string]string{"pdu_id": "2", "id": "1"}, 200)
	pduvValue(t, tel, "snmp_pdu_outlet_energy_kwh", map[string]string{"pdu_id": "1", "id": "2"}, 78.9)
	pduvLabels(t, tel, "snmp_pdu_outlet_power_info", map[string]string{"pdu_id": "1", "id": "3"}, map[string]string{"status": "off"})
	pduvValue(t, tel, "snmp_pdu_sensor_temperature_celsius", map[string]string{"id": "2"}, 30.1)
	pduvValue(t, tel, "snmp_pdu_sensor_humidity_ratio", map[string]string{"id": "1"}, 0.45)
	pduvCount(t, tel, "snmp_pdu_sensor_temperature_celsius", 2)
	pduvCount(t, tel, "snmp_pdu_sensor_humidity_ratio", 1)
	pduvCount(t, tel, "snmp_pdu_sensor_health_info", 3)
	pduvLabels(t, tel, "snmp_pdu_sensor_health_info", map[string]string{"id": "2", "type": "temperature"}, map[string]string{"health": "Warning"})
}

func TestEatonPDUNormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := pduvNormalize(t, e, "eaton_pdu", "telemetry")
	inv := pduvNormalize(t, e, "eaton_pdu", "inventory")

	// Daisy chain: strappingIndex 0 and 1 become pdu_id 1 and 2.
	pduvCount(t, inv, "snmp_pdu_system_info", 2)
	pduvLabels(t, inv, "snmp_pdu_system_info", map[string]string{"pdu_id": "1"}, map[string]string{
		"manufacturer": "Eaton", "model": "EMAB03", "serial_number": "G123A45678", "firmware_version": "06.00.0003",
		"hostname": "epdu-a", "rated_amps": "16", "rated_va_min": "11000",
	})
	pduvLabels(t, inv, "snmp_pdu_inlet_info", map[string]string{"pdu_id": "1"}, map[string]string{"input_type": "wye", "name": "Feed A", "rated_va": "11000"})
	pduvLabels(t, inv, "snmp_pdu_inlet_info", map[string]string{"pdu_id": "2"}, map[string]string{"input_type": "single_phase"})
	// Neutral current row is not a phase.
	pduvCount(t, inv, "snmp_pdu_phase_info", 4)
	pduvLabels(t, inv, "snmp_pdu_phase_info", map[string]string{"pdu_id": "1", "id": "3"}, map[string]string{"name": "L3", "rated_amps": "16"})
	// userDefined group 4 is not a breaker.
	pduvCount(t, inv, "snmp_pdu_breaker_info", 4)
	pduvLabels(t, inv, "snmp_pdu_breaker_info", map[string]string{"pdu_id": "1", "id": "2"}, map[string]string{"pole_type": "single", "phase_id": "2", "rated_amps": "16", "name": "Breaker 2"})
	assertAbsentLabel(t, inv, "snmp_pdu_breaker_info", "group_type")
	pduvLabels(t, inv, "snmp_pdu_outlet_info", map[string]string{"pdu_id": "1", "id": "3"}, map[string]string{"name": "server-c", "receptacle": "c19", "phase_id": "3", "rated_amps": "16", "switchable": "true"})
	pduvLabels(t, inv, "snmp_pdu_outlet_info", map[string]string{"pdu_id": "2", "id": "2"}, map[string]string{"receptacle": "other"})
	pduvCount(t, inv, "snmp_pdu_sensor_info", 3)

	// mA, mV, 0.001 PF, Wh, 0.1 Hz.
	pduvValue(t, tel, "snmp_pdu_inlet_power_watts", map[string]string{"pdu_id": "1", "id": "1"}, 2280)
	pduvValue(t, tel, "snmp_pdu_inlet_power_factor", map[string]string{"pdu_id": "1"}, 0.95)
	pduvValue(t, tel, "snmp_pdu_inlet_energy_kwh", map[string]string{"pdu_id": "1"}, 1234.567)
	pduvValue(t, tel, "snmp_pdu_inlet_frequency_hertz", map[string]string{"pdu_id": "2"}, 60)
	pduvValue(t, tel, "snmp_pdu_inlet_voltage_volts", map[string]string{"pdu_id": "2"}, 120.5)
	pduvValue(t, tel, "snmp_pdu_inlet_current_amperes", map[string]string{"pdu_id": "2"}, 8)
	if _, ok := pduvFind(tel, "snmp_pdu_inlet_power_reactive_var", map[string]string{"pdu_id": "2"}); ok {
		t.Error("negative inputTotalVAR (not available) was emitted")
	}
	pduvValue(t, tel, "snmp_pdu_phase_current_amperes", map[string]string{"pdu_id": "1", "id": "1"}, 4.12)
	pduvCount(t, tel, "snmp_pdu_phase_current_amperes", 4)
	pduvValue(t, tel, "snmp_pdu_phase_voltage_volts", map[string]string{"pdu_id": "1", "id": "3"}, 229.8)
	pduvCount(t, tel, "snmp_pdu_phase_voltage_volts", 4)
	pduvValue(t, tel, "snmp_pdu_phase_power_watts", map[string]string{"pdu_id": "1", "id": "2"}, 760)
	pduvValue(t, tel, "snmp_pdu_phase_load_ratio", map[string]string{"pdu_id": "1", "id": "1"}, 0.26)
	pduvLabels(t, tel, "snmp_pdu_phase_power_health_info", map[string]string{"pdu_id": "1", "id": "3"}, map[string]string{"health": "Warning"})
	pduvValue(t, tel, "snmp_pdu_breaker_current_amperes", map[string]string{"pdu_id": "1", "id": "1"}, 4.1)
	pduvCount(t, tel, "snmp_pdu_breaker_current_amperes", 4)
	pduvLabels(t, tel, "snmp_pdu_breaker_state_info", map[string]string{"pdu_id": "1", "id": "3"}, map[string]string{"status": "open"})
	pduvCount(t, tel, "snmp_pdu_breaker_state_info", 3)
	pduvValue(t, tel, "snmp_pdu_outlet_current_amperes", map[string]string{"pdu_id": "1", "id": "1"}, 1.25)
	pduvValue(t, tel, "snmp_pdu_outlet_voltage_volts", map[string]string{"pdu_id": "2", "id": "1"}, 120)
	pduvLabels(t, tel, "snmp_pdu_outlet_power_health_info", map[string]string{"pdu_id": "1", "id": "2"}, map[string]string{"health": "Warning"})
	pduvLabels(t, tel, "snmp_pdu_outlet_power_info", map[string]string{"pdu_id": "1", "id": "3"}, map[string]string{"status": "off"})
	// Unit 2 reports Fahrenheit: 77.0 F is 25 C. Disconnected probe 2 is skipped.
	pduvValue(t, tel, "snmp_pdu_sensor_temperature_celsius", map[string]string{"pdu_id": "2", "id": "1"}, 25)
	pduvValue(t, tel, "snmp_pdu_sensor_temperature_celsius", map[string]string{"pdu_id": "1", "id": "1"}, 24.5)
	pduvCount(t, tel, "snmp_pdu_sensor_temperature_celsius", 2)
	pduvValue(t, tel, "snmp_pdu_sensor_humidity_ratio", map[string]string{"pdu_id": "1", "id": "1"}, 0.452)
}

func TestVertivLiebertPDUNormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := pduvNormalize(t, e, "vertiv_liebert_pdu", "telemetry")
	inv := pduvNormalize(t, e, "vertiv_liebert_pdu", "inventory")

	pduvCount(t, inv, "snmp_pdu_system_info", 1)
	pduvLabels(t, inv, "snmp_pdu_system_info", map[string]string{"pdu_id": "1"}, map[string]string{
		"manufacturer": "Vertiv", "model": "MPHR3142", "serial_number": "1234567890", "firmware_version": "0.4.6.29",
		"hostname": "mph2-rack-b2", "rated_amps": "16", "rated_voltage_min": "230", "rated_voltage_max": "230",
	})
	pduvLabels(t, inv, "snmp_pdu_inlet_info", map[string]string{"id": "1"}, map[string]string{"input_type": "wye", "name": "PEM: 1-1"})
	pduvCount(t, inv, "snmp_pdu_phase_info", 3)
	pduvLabels(t, inv, "snmp_pdu_phase_info", map[string]string{"id": "2"}, map[string]string{"name": "L2", "rated_amps": "16"})
	// Branch 1 has no user label: the system label fills name.
	pduvLabels(t, inv, "snmp_pdu_breaker_info", map[string]string{"id": "1"}, map[string]string{"name": "1-A", "phase_id": "1", "rated_amps": "16", "outlet_count": "2"})
	pduvLabels(t, inv, "snmp_pdu_breaker_info", map[string]string{"id": "2"}, map[string]string{"name": "Branch B"})
	assertAbsentLabel(t, inv, "snmp_pdu_breaker_info", "sys_label")
	pduvLabels(t, inv, "snmp_pdu_outlet_info", map[string]string{"id": "1.1"}, map[string]string{"name": "Server1_p13", "breaker_id": "1", "receptacle": "c13", "phase_id": "1", "switchable": "true"})
	pduvLabels(t, inv, "snmp_pdu_outlet_info", map[string]string{"id": "1.2"}, map[string]string{"name": "1-A-2", "receptacle": "c19"})
	pduvLabels(t, inv, "snmp_pdu_outlet_info", map[string]string{"id": "2.1"}, map[string]string{"switchable": "false"})
	pduvLabels(t, inv, "snmp_pdu_sensor_info", map[string]string{"id": "2"}, map[string]string{"type": "humidity", "name": "SNSR: 1-2"})

	pduvValue(t, tel, "snmp_pdu_inlet_power_watts", map[string]string{"pdu_id": "1", "id": "1"}, 1500)
	pduvValue(t, tel, "snmp_pdu_inlet_power_factor", map[string]string{"id": "1"}, 0.94)
	pduvValue(t, tel, "snmp_pdu_inlet_energy_kwh", map[string]string{"id": "1"}, 2045)
	// 0.1 V, 0.01 A.
	pduvValue(t, tel, "snmp_pdu_phase_voltage_volts", map[string]string{"id": "1", "inlet_id": "1"}, 238.1)
	pduvValue(t, tel, "snmp_pdu_phase_current_amperes", map[string]string{"id": "1"}, 2.42)
	pduvValue(t, tel, "snmp_pdu_breaker_current_amperes", map[string]string{"id": "1"}, 2.28)
	pduvValue(t, tel, "snmp_pdu_breaker_energy_kwh", map[string]string{"id": "2"}, 200)
	pduvValue(t, tel, "snmp_pdu_outlet_current_amperes", map[string]string{"id": "1.2"}, 1.08)
	pduvValue(t, tel, "snmp_pdu_outlet_frequency_hertz", map[string]string{"id": "2.1"}, 50)
	pduvCount(t, tel, "snmp_pdu_outlet_current_amperes", 4)
	pduvLabels(t, tel, "snmp_pdu_outlet_power_info", map[string]string{"id": "2.2"}, map[string]string{"status": "off"})
	pduvLabels(t, tel, "snmp_pdu_outlet_power_health_info", map[string]string{"id": "1.2"}, map[string]string{"health": "Warning"})
	pduvValue(t, tel, "snmp_pdu_sensor_temperature_celsius", map[string]string{"id": "1"}, 23.5)
	pduvValue(t, tel, "snmp_pdu_sensor_humidity_ratio", map[string]string{"id": "2"}, 0.452)
	pduvCount(t, tel, "snmp_pdu_sensor_temperature_celsius", 1)
}

// Vendors that share an enterprise with UPSes must be gated by requires_oid,
// and the APC pack must not claim the UPS product branch.
func TestPDUNewVendorsDetection(t *testing.T) {
	c := loadCatalog(t)
	for vendor, oid := range map[string]string{
		"apc_pdu":            "1.3.6.1.4.1.318.1.1.26",
		"eaton_pdu":          "1.3.6.1.4.1.534.6.6.7",
		"vertiv_liebert_pdu": "1.3.6.1.4.1.476.1.42.3.8",
	} {
		pack, ok := c.Vendors[vendor]
		if !ok {
			t.Fatalf("vendor %s missing", vendor)
		}
		if pack.Class != "pdu" || pack.Profile.RequiresOID != oid {
			t.Errorf("%s: class %q requires_oid %q, want pdu / %s", vendor, pack.Class, pack.Profile.RequiresOID, oid)
		}
	}
	for oid, want := range map[string]string{
		"1.3.6.1.4.1.318.1.3.4.6":  "apc_pdu",
		"1.3.6.1.4.1.318.1.3.4.8":  "apc_pdu",
		"1.3.6.1.4.1.534.6.6.7":    "eaton_pdu",
		"1.3.6.1.4.1.476.1.42":     "vertiv_liebert_pdu",
		"1.3.6.1.4.1.476.1.42.4.8": "vertiv_liebert_pdu",
	} {
		if got := c.VendorCandidates(oid); !slices.Contains(got, want) {
			t.Errorf("VendorCandidates(%s) = %v, want %s among them", oid, got, want)
		}
	}
	for _, oid := range []string{"1.3.6.1.4.1.318.1.3.27", "1.3.6.1.4.1.318.1.3.15", "1.3.6.1.4.1.534.1", "1.3.6.1.4.1.705.1", "1.3.6.1.4.1.534.6.6.6"} {
		for _, id := range c.VendorCandidates(oid) {
			if id == "apc_pdu" || id == "eaton_pdu" {
				t.Errorf("VendorCandidates(%s) includes %s", oid, id)
			}
		}
	}
}
