// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize_test

import (
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/normalize"
	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

// The storage_{netapp,powerscale,ddn_sfa} packs are checked against synthetic
// scrapes (testdata/synthetic/storage-*): walks written from the MIBs and
// replayed through snmp_exporter. They pin the pack wiring, not device behaviour.

func storNormalize(t *testing.T, e *normalize.Engine, vendor, module string) []promutil.Series {
	t.Helper()
	return normalizeModule(t, e, vendor, module, syntheticDir+"storage-"+vendor+"/"+module+".raw.prom")
}

// storFind returns the first series of name whose labels include all of want.
func storFind(series []promutil.Series, name string, want map[string]string) (promutil.Series, bool) {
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

func storAssertValue(t *testing.T, series []promutil.Series, name string, sel map[string]string, want float64) {
	t.Helper()
	s, ok := storFind(series, name, sel)
	if !ok {
		t.Fatalf("%s%v missing", name, sel)
	}
	if s.Value != want {
		t.Errorf("%s%v = %v, want %v", name, sel, s.Value, want)
	}
}

func storAssertPresent(t *testing.T, series []promutil.Series, name string, sel map[string]string) {
	t.Helper()
	if _, ok := storFind(series, name, sel); !ok {
		t.Errorf("%s%v missing", name, sel)
	}
}

func TestStorageNetAppNormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := storNormalize(t, e, "netapp", "telemetry")
	inv := storNormalize(t, e, "netapp", "inventory")

	// Release extracted from productVersion; cluster serial wins over productSerialNum.
	assertLabels(t, inv, "snmp_storage_system_info", "", "", map[string]string{
		"manufacturer":     "NetApp",
		"model":            "AFF-A400",
		"firmware_version": "9.8P3",
		"serial_number":    "1-80-000011",
		"cluster_name":     "fas-cl01",
		"cluster_id":       "8c1d0a3e-55aa-11eb-9b2d-00a098000001",
		"hostname":         "fas-cl01",
	})
	assertAbsentLabel(t, inv, "snmp_storage_system_info", "version")
	assertAbsentLabel(t, inv, "snmp_storage_system_info", "node_serial")
	assertLabels(t, inv, "snmp_storage_node_info", "id", "fas-cl01-02", map[string]string{
		"model": "AFF-A400", "serial_number": "721900000002", "firmware_version": "9.8P3", "manufacturer": "NetApp",
	})
	assertLabels(t, inv, "snmp_storage_pool_info", "id", "vol_data1", map[string]string{
		"type": "volume", "svm": "svm_nas", "parent": "aggr1_data",
	})
	assertLabels(t, inv, "snmp_storage_pool_info", "id", "aggr1_data", map[string]string{
		"type": "aggregate", "raid_type": "raid_dp", "node_id": "fas-cl01-02",
	})
	assertLabels(t, inv, "snmp_storage_enclosure_info", "id", "2", map[string]string{
		"name": "1.11", "model": "DS224C", "disk_bays": "24", "node_id": "fas-cl01-02",
	})

	// Health: miscGlobalStatus nonCritical(4), cDOT node status critical(5).
	assertLabels(t, tel, "snmp_storage_system_health_info", "", "", map[string]string{"health": "Warning"})
	assertLabels(t, tel, "snmp_storage_node_health_info", "id", "fas-cl01-02", map[string]string{"health": "Critical"})
	assertLabels(t, tel, "snmp_storage_node_health_info", "id", "fas-cl01-01", map[string]string{"health": "OK"})
	assertLabels(t, tel, "snmp_storage_battery_health_info", "node_id", "fas-cl01-02", map[string]string{
		"health": "Warning", "state": "near_end_of_life",
	})
	assertLabels(t, tel, "snmp_storage_enclosure_health_info", "id", "2", map[string]string{"health": "Critical", "state": "inactive"})
	storAssertValue(t, tel, "snmp_storage_node_cluster_connected", map[string]string{"id": "fas-cl01-02"}, 0)
	storAssertValue(t, tel, "snmp_storage_node_over_temperature", map[string]string{"id": "fas-cl01-02"}, 1)
	storAssertValue(t, tel, "snmp_storage_node_over_temperature", map[string]string{"id": "fas-cl01-01"}, 0)
	storAssertValue(t, tel, "snmp_storage_node_failed_fans", map[string]string{"id": "fas-cl01-02"}, 1)
	// TimeTicks 864000000 hundredths.
	storAssertValue(t, tel, "snmp_storage_node_uptime_seconds", map[string]string{"id": "fas-cl01-01"}, 8640000)

	// dfTable KB x 1024; snapshot reserve rows left out; /vol/<name>/ trimmed to the name.
	storAssertValue(t, tel, "snmp_storage_pool_capacity_bytes", map[string]string{"id": "aggr1_data", "type": "aggregate"}, 20000000000*1024)
	storAssertValue(t, tel, "snmp_storage_pool_used_bytes", map[string]string{"id": "vol_data1", "type": "volume", "svm": "svm_nas"}, 1027604480*1024)
	storAssertValue(t, tel, "snmp_storage_pool_available_bytes", map[string]string{"id": "vol0", "svm": "fas-cl01-01"}, 120000000*1024)
	if n := countMetric(tel, "snmp_storage_pool_capacity_bytes"); n != 4 {
		t.Errorf("want 4 pool capacity rows (no .snapshot), got %d", n)
	}
	assertAbsentLabel(t, tel, "snmp_storage_pool_capacity_bytes", "fs")
	assertLabels(t, tel, "snmp_storage_pool_health_info", "id", "vol_archive", map[string]string{
		"health": "Critical", "state": "offline", "type": "volume", "svm": "svm_nas",
	})
	assertLabels(t, tel, "snmp_storage_pool_health_info", "id", "aggr1_data", map[string]string{
		"health": "OK", "status": "raid_dp, aggr, degraded",
	})

	storAssertValue(t, tel, "snmp_storage_disks", map[string]string{"state": "total"}, 48)
	storAssertValue(t, tel, "snmp_storage_disks", map[string]string{"state": "failed"}, 1)
	storAssertValue(t, tel, "snmp_storage_read_bytes_total", map[string]string{"layer": "disk"}, 81234567890123)
}

func TestStoragePowerScaleNormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := storNormalize(t, e, "powerscale", "telemetry")
	inv := storNormalize(t, e, "powerscale", "inventory")

	assertLabels(t, inv, "snmp_storage_system_info", "", "", map[string]string{
		"manufacturer":     "Dell",
		"firmware_version": "9.4.0.12",
		"cluster_name":     "pscale",
		"hostname":         "pscale-1",
	})
	assertAbsentLabel(t, inv, "snmp_storage_system_info", "descr")
	assertLabels(t, inv, "snmp_storage_node_info", "id", "pscale-1", map[string]string{
		"model": "F710-1U-Dual-512GB-2x1GE-2x100GE QSFP+-300TB SSD", "serial_number": "JWXEB220400001", "type": "storage",
	})
	// node_id comes from the scalar nodeName; the EMPTY bay is skipped.
	assertLabels(t, inv, "snmp_storage_disk_info", "id", "2", map[string]string{
		"node_id": "pscale-1", "model": "KPM6XRUG15T3", "serial_number": "X0R0A0002TQ8", "bay": "2", "name": "/dev/da2",
	})
	if n := countMetric(inv, "snmp_storage_disk_info"); n != 3 {
		t.Errorf("want 3 disk_info rows (empty bay skipped), got %d", n)
	}
	storAssertValue(t, inv, "snmp_storage_disk_capacity_bytes", map[string]string{"id": "1", "node_id": "pscale-1"}, 15362991415296)

	// clusterHealth attn(1) -> Warning; disk text states.
	assertLabels(t, tel, "snmp_storage_system_health_info", "", "", map[string]string{"health": "Warning"})
	assertLabels(t, tel, "snmp_storage_node_health_info", "id", "pscale-1", map[string]string{"health": "OK"})
	assertLabels(t, tel, "snmp_storage_disk_health_info", "id", "2", map[string]string{"health": "Warning", "state": "SMARTFAIL"})
	assertLabels(t, tel, "snmp_storage_disk_health_info", "id", "3", map[string]string{"health": "Critical", "node_id": "pscale-1"})
	if n := countMetric(tel, "snmp_storage_disk_health_info"); n != 3 {
		t.Errorf("want 3 disk health rows (empty bay skipped), got %d", n)
	}

	storAssertValue(t, tel, "snmp_storage_pool_capacity_bytes", map[string]string{"id": "ifs", "type": "filesystem"}, 1205000000000000)
	storAssertValue(t, tel, "snmp_storage_pool_available_bytes", map[string]string{"id": "ifs"}, 452000000000000)
	// tempSensorValue is a string.
	storAssertValue(t, tel, "snmp_storage_temperature_celsius", map[string]string{"id": "2", "name": "Temp_CPU0", "node_id": "pscale-1"}, 51.5)
	storAssertValue(t, tel, "snmp_storage_fan_speed_rpm", map[string]string{"id": "1", "name": "Fan0_Speed"}, 10560)
	storAssertValue(t, tel, "snmp_storage_write_bytes_total", map[string]string{"layer": "filesystem"}, 912345678901234)
}

func TestStorageDDNSFANormalization(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := storNormalize(t, e, "ddn_sfa", "telemetry")
	inv := storNormalize(t, e, "ddn_sfa", "inventory")

	assertLabels(t, inv, "snmp_storage_system_info", "", "", map[string]string{
		"manufacturer": "DDN", "cluster_name": "sfa-prod-01", "hostname": "sfa7990x-c0",
	})
	assertLabels(t, inv, "snmp_storage_disk_info", "id", "101", map[string]string{
		"pool_id": "0", "enclosure_id": "0", "bay": "2", "wwn": "5000C500A1B2C302",
	})
	assertLabels(t, inv, "snmp_storage_pool_info", "id", "1", map[string]string{"type": "pool", "usage": "spare"})
	storAssertValue(t, inv, "snmp_storage_pool_disks", map[string]string{"id": "0"}, 10)

	assertLabels(t, tel, "snmp_storage_disk_health_info", "id", "101", map[string]string{"health": "Critical", "state": "failed"})
	assertLabels(t, tel, "snmp_storage_disk_health_info", "id", "102", map[string]string{"health": "Warning", "state": "predicted_failure"})
	storAssertPresent(t, tel, "snmp_storage_temperature_health_info", map[string]string{"id": "2", "health": "Warning", "enclosure_id": "0", "position": "2"})
	storAssertPresent(t, tel, "snmp_storage_fan_health_info", map[string]string{"id": "2", "health": "Critical"})
	storAssertPresent(t, tel, "snmp_storage_psu_health_info", map[string]string{"id": "3", "health": "Critical", "enclosure_id": "1"})
	if n := countMetric(tel, "snmp_storage_psu_health_info"); n != 3 {
		t.Errorf("want 3 PSU health rows, got %d", n)
	}
}

// Detection: sysObjectIDs seen on these arrays pick the storage packs first.
func TestStorageVendorCandidates(t *testing.T) {
	c := loadCatalog(t)
	for _, tc := range []struct{ oid, want string }{
		{"1.3.6.1.4.1.789.2.5", "netapp"},
		{"1.3.6.1.4.1.12124.1", "powerscale"},
		{"1.3.6.1.4.1.12325.1.1.2.1.1", "powerscale"},
		{"1.3.6.1.4.1.6894.2", "ddn_sfa"},
	} {
		got := c.VendorCandidates(tc.oid)
		if len(got) == 0 || got[0] != tc.want {
			t.Errorf("VendorCandidates(%s) = %v, want %s first", tc.oid, got, tc.want)
		}
	}
	// SFA controllers report the net-snmp Linux sysObjectID: ddn_sfa is a fallback
	// tried before the generic standard-MIB packs.
	got := c.VendorCandidates("1.3.6.1.4.1.8072.3.2.10")
	idx := map[string]int{}
	for i, id := range got {
		idx[id] = i
	}
	if _, ok := idx["ddn_sfa"]; !ok {
		t.Fatalf("ddn_sfa not a candidate for net-snmp Linux: %v", got)
	}
	for _, generic := range []string{"ups_generic", "switch_generic", "server_generic"} {
		if i, ok := idx[generic]; ok && i < idx["ddn_sfa"] {
			t.Errorf("%s tried before ddn_sfa: %v", generic, got)
		}
	}
}
