// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize_test

import (
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/normalize"
	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

// The switch_{arista,cisco,juniper} packs are checked against synthetic
// scrapes (testdata/synthetic): walks written from the MIBs and replayed
// through snmp_exporter. They pin the pack wiring, not device behaviour.

const syntheticDir = "internal/normalize/testdata/synthetic/"

func normalizeSynthetic(t *testing.T, e *normalize.Engine, vendor, module string) []promutil.Series {
	t.Helper()
	return normalizeModule(t, e, vendor, module, syntheticDir+"switch-"+vendor+"/"+module+".raw.prom")
}

func assertLabels(t *testing.T, series []promutil.Series, name, key, val string, want map[string]string) {
	t.Helper()
	got, ok := findInfo(series, name, key, val)
	if !ok {
		t.Fatalf("%s{%s=%q} missing", name, key, val)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s{%s=%q} label %s = %q, want %q (all: %v)", name, key, val, k, got[k], v, got)
		}
	}
}

func assertAbsentLabel(t *testing.T, series []promutil.Series, name, label string) {
	t.Helper()
	for _, s := range series {
		if s.Name == name {
			if _, ok := s.Labels[label]; ok {
				t.Errorf("%s carries internal label %q: %v", name, label, s.Labels)
			}
		}
	}
}

func assertCommonSwitch(t *testing.T, tel, inv []promutil.Series) {
	t.Helper()
	for _, m := range []string{"snmp_switch_if_oper_status", "snmp_switch_if_in_octets", "snmp_switch_cpu_load"} {
		if countMetric(tel, m) < 1 {
			t.Errorf("telemetry missing %s", m)
		}
	}
	for _, m := range []string{"snmp_switch_system_info", "snmp_switch_ethernet_info"} {
		if countMetric(inv, m) < 1 {
			t.Errorf("inventory missing %s", m)
		}
	}
	if n := countMetric(inv, "snmp_switch_system_info"); n != 1 {
		t.Errorf("want 1 system_info, got %d", n)
	}
	// The chassis ID is a MAC (subtype macAddress): decoded from hex.
	assertLabels(t, inv, "snmp_switch_lldp_neighbor_info", "remote_index", "1", map[string]string{
		"remote_chassis_id":      "00:11:22:33:44:55",
		"remote_chassis_id_type": "macAddress",
		"remote_port_id":         "Ethernet1/49",
		"remote_port_id_type":    "interfaceName",
	})
}

func TestAristaSwitchNormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := normalizeSynthetic(t, e, "arista", "telemetry")
	inv := normalizeSynthetic(t, e, "arista", "inventory")
	assertCommonSwitch(t, tel, inv)

	// entPhySensorValue scaled by entPhySensorPrecision; name from entPhysicalName.
	assertGauge(t, tel, "snmp_switch_temp_celsius", "id", "100006001", 42.5)
	assertLabels(t, tel, "snmp_switch_temp_celsius", "id", "100006001", map[string]string{"name": "Cpu temp sensor"})
	assertLabels(t, tel, "snmp_switch_psu_health_info", "id", "100006201", map[string]string{"health": "Critical", "name": "PowerSupply2"})
	assertLabels(t, tel, "snmp_switch_fan_health_info", "id", "100601111", map[string]string{"health": "OK"})
	if n := countMetric(tel, "snmp_switch_psu_health_info"); n != 2 {
		t.Errorf("want 2 PSU health rows (class 6 only), got %d", n)
	}

	// Model, serial and hw_rev come from the chassis entity (keep_if_field_equals class 3);
	// firmware is extracted from sysDescr.
	assertLabels(t, inv, "snmp_switch_system_info", "", "", map[string]string{
		"manufacturer":     "Arista",
		"model":            "DCS-7050SX3-48YC12",
		"serial_number":    "JPE20000001",
		"firmware_version": "4.28.3M",
	})
	assertAbsentLabel(t, inv, "snmp_switch_system_info", "class")
	assertAbsentLabel(t, tel, "snmp_switch_psu_health_info", "class")
}

func TestCiscoSwitchNormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := normalizeSynthetic(t, e, "cisco", "telemetry")
	inv := normalizeSynthetic(t, e, "cisco", "inventory")
	assertCommonSwitch(t, tel, inv)

	assertGauge(t, tel, "snmp_switch_cpu_load", "id", "1", 7)
	// cpmCPUMemoryUsed/Free are in KiB.
	assertGauge(t, tel, "snmp_switch_memory_used_bytes", "id", "1", 6e6*1024)
	assertGauge(t, tel, "snmp_switch_memory_free_bytes", "id", "1", 18e6*1024)
	assertGauge(t, tel, "snmp_switch_temp_celsius", "id", "21591", 45)
	assertLabels(t, tel, "snmp_switch_temp_celsius", "id", "21591", map[string]string{"name": "module-1 BACK"})
	assertLabels(t, tel, "snmp_switch_psu_health_info", "id", "471", map[string]string{"health": "Critical", "name": "PowerSupply-2"})
	assertLabels(t, tel, "snmp_switch_fan_health_info", "id", "534", map[string]string{"health": "OK", "name": "Fan Module-1"})

	assertLabels(t, inv, "snmp_switch_system_info", "", "", map[string]string{
		"manufacturer":     "Cisco",
		"model":            "N9K-C93180YC-FX",
		"serial_number":    "FDO21000001",
		"firmware_version": "9.3(8)",
	})
}

func TestJuniperSwitchNormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := normalizeSynthetic(t, e, "juniper", "telemetry")
	inv := normalizeSynthetic(t, e, "juniper", "inventory")
	assertCommonSwitch(t, tel, inv)

	// CPU and memory only for Routing Engines (container 9); id is the
	// templated 4-part jnxOperating index.
	if n := countMetric(tel, "snmp_switch_cpu_load"); n != 1 {
		t.Errorf("want 1 cpu_load (routing engine only), got %d", n)
	}
	assertLabels(t, tel, "snmp_switch_cpu_load", "id", "9.1.0.0", map[string]string{"name": "Routing Engine 0"})
	assertGauge(t, tel, "snmp_switch_cpu_load", "id", "9.1.0.0", 12)
	used, okU := findGauge(tel, "snmp_switch_memory_used_bytes", "id", "9.1.0.0")
	free, okF := findGauge(tel, "snmp_switch_memory_free_bytes", "id", "9.1.0.0")
	if !okU || !okF || used <= 0 || free <= 0 {
		t.Fatalf("memory used=%v(%v) free=%v(%v)", used, okU, free, okF)
	}
	assertLabels(t, tel, "snmp_switch_psu_health_info", "id", "2", map[string]string{"health": "Critical", "name": "Power Supply 1"})
	assertLabels(t, tel, "snmp_switch_fan_health_info", "id", "1.2", map[string]string{"health": "Warning", "name": "Fan Tray 0 Fan 1"})

	assertLabels(t, inv, "snmp_switch_system_info", "", "", map[string]string{
		"manufacturer":     "Juniper",
		"model":            "qfx5120-48y-8c",
		"serial_number":    "WS3720000001",
		"firmware_version": "21.4R3-S4.9",
	})
	assertAbsentLabel(t, inv, "snmp_switch_system_info", "box_descr")
	assertLabels(t, inv, "snmp_switch_fan_info", "id", "1.2", map[string]string{"tray_id": "1"})
	assertAbsentLabel(t, inv, "snmp_switch_fan_info", "container")
	assertLabels(t, inv, "snmp_switch_psu_info", "id", "1", map[string]string{"part_number": "740-073765"})
}

// LLDP IDs are decoded by subtype: network address → IP, interface name → text,
// a MAC the exporter already formatted stays, and a type with no decoder
// (agentCircuitId, non-printable bytes) stays hex.
func TestLLDPNeighborIDDecoding(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	inv := normalizeSynthetic(t, e, "cisco", "inventory")
	assertLabels(t, inv, "snmp_switch_lldp_neighbor_info", "remote_index", "2", map[string]string{
		"remote_chassis_id": "10.0.0.1",
		"remote_port_id":    "AA:BB:CC:00:00:01",
	})
	assertLabels(t, inv, "snmp_switch_lldp_neighbor_info", "remote_index", "3", map[string]string{
		"remote_chassis_id": "Eth-1",
		"remote_port_id":    "0x00FF",
	})
}
