// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize_test

import (
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/normalize"
)

// The nvidia pack covers Onyx (switch-nvidia/{telemetry,inventory}.raw.prom) and
// Cumulus Linux (switch-nvidia/cumulus-*.raw.prom); switch_generic is the
// standard-MIB fallback. All fixtures are synthetic walks written from the MIBs.

func TestNvOnyxSwitchNormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := normalizeSynthetic(t, e, "nvidia", "telemetry")
	inv := normalizeSynthetic(t, e, "nvidia", "inventory")
	assertCommonSwitch(t, tel, inv)

	// entPhySensorValue 528 with precision 1; name falls back to entPhysicalDescr when empty.
	assertGauge(t, tel, "snmp_switch_temp_celsius", "id", "31", 52.8)
	assertLabels(t, tel, "snmp_switch_temp_celsius", "id", "30", map[string]string{"name": "Board AMB temp"})
	// MELLANOX-ENTITY-STATE-MIB: criticalFault(5) → Critical, nonCriticalFault(6) → Warning.
	assertLabels(t, tel, "snmp_switch_psu_health_info", "id", "11", map[string]string{"health": "Critical", "name": "PS2"})
	assertLabels(t, tel, "snmp_switch_fan_health_info", "id", "21", map[string]string{"health": "Warning", "name": "FAN2"})
	assertLabels(t, tel, "snmp_switch_card_health_info", "id", "2", map[string]string{"health": "OK", "chassis_id": "1"})
	// The chassis row (class 3) has a state too; it must not show up as a PSU or fan.
	if n := countMetric(tel, "snmp_switch_psu_health_info"); n != 2 {
		t.Errorf("want 2 PSU health rows, got %d", n)
	}
	if n := countMetric(tel, "snmp_switch_fan_health_info"); n != 2 {
		t.Errorf("want 2 fan health rows, got %d", n)
	}
	assertGauge(t, tel, "snmp_switch_if_fcs_errors", "if_index", "2", 20)

	assertLabels(t, inv, "snmp_switch_system_info", "", "", map[string]string{
		"manufacturer":     "Mellanox",
		"model":            "MSN2410-CB2F",
		"serial_number":    "MT2000X00001",
		"firmware_version": "3.9.3124",
		"hostname":         "leaf1-onyx",
	})
	for _, l := range []string{"class", "chassis_descr", "model_name", "sw_rev", "sys_descr"} {
		assertAbsentLabel(t, inv, "snmp_switch_system_info", l)
	}
	// Only the port entity with a vendor name is a transceiver.
	if n := countMetric(inv, "snmp_switch_transceiver_info"); n != 1 {
		t.Errorf("want 1 transceiver, got %d", n)
	}
	assertLabels(t, inv, "snmp_switch_transceiver_info", "name", "Eth1/1", map[string]string{
		"if_index": "1", "model": "MCP1600-C003", "manufacturer": "Mellanox",
	})
}

func TestNvCumulusSwitchNormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := normalizeModule(t, e, "nvidia", "telemetry", syntheticDir+"switch-nvidia/cumulus-telemetry.raw.prom")
	inv := normalizeModule(t, e, "nvidia", "inventory", syntheticDir+"switch-nvidia/cumulus-inventory.raw.prom")
	assertCommonSwitch(t, tel, inv)

	assertGauge(t, tel, "snmp_switch_temp_celsius", "id", "100000001", 41.5)
	assertLabels(t, tel, "snmp_switch_temp_celsius", "id", "100000001", map[string]string{"name": "Temp1"})
	// entPhySensorOperStatus on the PSU / fan entities: nonoperational(3) → Critical.
	assertLabels(t, tel, "snmp_switch_psu_health_info", "id", "110000002", map[string]string{"health": "Critical", "name": "PSU2"})
	assertLabels(t, tel, "snmp_switch_psu_health_info", "id", "110000001", map[string]string{"health": "OK"})
	assertLabels(t, tel, "snmp_switch_fan_health_info", "id", "100011002", map[string]string{"health": "Critical", "name": "Fan2"})
	// Sensor rows on temperature entities (class 8) are not PSU or fan health.
	if n := countMetric(tel, "snmp_switch_psu_health_info"); n != 2 {
		t.Errorf("want 2 PSU health rows, got %d", n)
	}
	if n := countMetric(tel, "snmp_switch_fan_health_info"); n != 2 {
		t.Errorf("want 2 fan health rows, got %d", n)
	}

	// Model from the chassis description (ONIE product name), version from sysDescr.
	assertLabels(t, inv, "snmp_switch_system_info", "", "", map[string]string{
		"manufacturer":     "Cumulus Networks",
		"model":            "MSN2010-CB2F",
		"serial_number":    "MT2001X00002",
		"firmware_version": "5.4.0",
	})
	assertLabels(t, inv, "snmp_switch_transceiver_info", "name", "swp1", map[string]string{
		"if_index": "1", "manufacturer": "FINISAR CORP.", "serial_number": "FNS00000001",
	})
}

func TestNvGenericSwitchNormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := normalizeSynthetic(t, e, "switch_generic", "telemetry")
	inv := normalizeSynthetic(t, e, "switch_generic", "inventory")
	assertCommonSwitch(t, tel, inv)

	assertGauge(t, tel, "snmp_switch_temp_celsius", "id", "5", 33.4)
	assertLabels(t, tel, "snmp_switch_temp_celsius", "id", "5", map[string]string{"name": "Inlet temperature"})
	// ENTITY-STATE-MIB entStateOper: disabled(2) → Critical, testing(4) → Warning.
	assertLabels(t, tel, "snmp_switch_psu_health_info", "id", "3", map[string]string{"health": "Critical", "name": "PSU 2"})
	assertLabels(t, tel, "snmp_switch_fan_health_info", "id", "4", map[string]string{"health": "Warning"})
	if n := countMetric(tel, "snmp_switch_psu_health_info"); n != 2 {
		t.Errorf("want 2 PSU health rows, got %d", n)
	}

	assertLabels(t, inv, "snmp_switch_system_info", "", "", map[string]string{
		"model":            "ACME-48G",
		"serial_number":    "ACM0000001",
		"firmware_version": "2.1.0",
		"hostname":         "edge-generic",
	})
	// No ENTITY manufacturer: the label stays out rather than being guessed.
	assertAbsentLabel(t, inv, "snmp_switch_system_info", "manufacturer")
	assertAbsentLabel(t, inv, "snmp_switch_system_info", "class")
}

func TestNvSwitchVendorCandidates(t *testing.T) {
	c := loadCatalog(t)
	for oid, want := range map[string]string{
		"1.3.6.1.4.1.33049.1.1.1.2410": "nvidia", // Onyx SN2410
		"1.3.6.1.4.1.33049.2.3.2.1":    "nvidia", // MLNX-OS IS5035
		"1.3.6.1.4.1.40310":            "nvidia", // Cumulus Linux
	} {
		if got := c.VendorCandidates(oid); len(got) == 0 || got[0] != want {
			t.Errorf("VendorCandidates(%s) = %v, want %s first", oid, got, want)
		}
	}
	p := c.Vendors["switch_generic"].Profile
	if p.Fallback != 20 || p.RequiresOID != "1.3.6.1.2.1.17.1.1" || len(p.SysObjectIDs) != 0 {
		t.Errorf("switch_generic profile: fallback=%d requires_oid=%q sysObjectID=%v", p.Fallback, p.RequiresOID, p.SysObjectIDs)
	}
	// Dell OS9 is claimed by no pack, so the fallback is a candidate.
	found := false
	for _, id := range c.VendorCandidates("1.3.6.1.4.1.6027.1.3.20") {
		if id == "switch_generic" {
			found = true
		}
	}
	if !found {
		t.Errorf("switch_generic is not a candidate for an unclaimed switch")
	}
}
