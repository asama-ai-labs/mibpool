// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/fixturesan"
	"github.com/asama-ai-labs/mibpool/internal/normalize"
	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func loadCatalog(t *testing.T) *normalize.Catalog {
	t.Helper()
	dir := filepath.Join(repoRoot(t), "deploy", "normalize")
	c, err := normalize.LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func loadFixture(t *testing.T, name string) []promutil.Series {
	t.Helper()
	candidates := []string{
		filepath.Join(repoRoot(t), "docs", "scrapes", name),
	}
	switch name {
	case "dell_telemetry.prom":
		candidates = append(candidates, fixturesan.FixturePath(repoRoot(t), "fixtures/testdata/server/dell-poweredge-r630/telemetry.raw.prom"))
	case "hp_telemetry.prom":
		candidates = append(candidates, fixturesan.FixturePath(repoRoot(t), "fixtures/testdata/server/hpe-proliant-dl380-gen10/telemetry.raw.prom"))
	case "lenovo_telemetry.prom":
		candidates = append(candidates, fixturesan.FixturePath(repoRoot(t), "fixtures/testdata/server/lenovo-thinksystem-sr630-v2/telemetry.raw.prom"))
	}
	var lastErr error
	for _, path := range candidates {
		f, err := os.Open(path)
		if err != nil {
			if !os.IsNotExist(err) {
				lastErr = err
			} else if lastErr == nil || os.IsNotExist(lastErr) {
				lastErr = err
			}
			continue
		}
		series, err := promutil.ParseText(f)
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
		return series
	}
	if os.IsNotExist(lastErr) {
		t.Skipf("fixtures submodule not present: %s", name)
	}
	t.Fatalf("missing fixture %s: %v", name, lastErr)
	return nil
}

func hasMetric(series []promutil.Series, name string) bool {
	for _, s := range series {
		if s.Name == name {
			return true
		}
	}
	return false
}

func findGauge(series []promutil.Series, name, labelKey, labelVal string) (float64, bool) {
	for _, s := range series {
		if s.Name != name {
			continue
		}
		if labelKey != "" && s.Labels[labelKey] != labelVal {
			continue
		}
		return s.Value, true
	}
	return 0, false
}

func findInfo(series []promutil.Series, name, labelKey, labelVal string) (map[string]string, bool) {
	for _, s := range series {
		if s.Name != name {
			continue
		}
		if labelKey != "" && s.Labels[labelKey] != labelVal {
			continue
		}
		return s.Labels, true
	}
	return nil, false
}

func countMetric(series []promutil.Series, name string) int {
	n := 0
	for _, s := range series {
		if s.Name == name {
			n++
		}
	}
	return n
}

func loadTestdataFixture(t *testing.T, rel string) []promutil.Series {
	t.Helper()
	path := fixturesan.FixturePath(repoRoot(t), rel)
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			t.Skipf("testdata not present: %s", rel)
		}
		t.Fatal(err)
	}
	defer f.Close()
	series, err := promutil.ParseText(f)
	if err != nil {
		t.Fatal(err)
	}
	return series
}

func TestDellInventoryNormalization(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadTestdataFixture(t, "fixtures/testdata/server/dell-poweredge-r630/inventory.raw.prom")
	out, err := e.Normalize(normalize.Request{
		VendorID:     "dell",
		ClientModule: "inventory",
		Identity:     normalize.ExtractIdentity(raw),
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}

	sys, ok := findInfo(out, "snmp_server_system_info", "", "")
	if !ok {
		t.Fatal("missing snmp_server_system_info")
	}
	if sys["manufacturer"] != "Dell" || sys["model"] != "PowerEdge R630" || sys["serial_number"] != "DUMMY-TAG-0001" {
		t.Fatalf("system info: %+v", sys)
	}

	cpu, ok := findInfo(out, "snmp_server_processor_info", "id", "1")
	if !ok {
		t.Fatal("missing processor 1")
	}
	if cpu["total_cores"] != "12" || cpu["total_threads"] != "24" || cpu["speed_mhz"] != "2200" {
		t.Fatalf("processor 1: %+v", cpu)
	}
	if cpu["socket"] != "CPU.Socket.1" {
		t.Fatalf("processor socket: %+v", cpu)
	}

	mem, ok := findInfo(out, "snmp_server_memory_info", "id", "1")
	if !ok {
		t.Fatal("missing memory module 1")
	}
	if mem["capacity_mib"] != "32768" || mem["manufacturer"] != "Samsung" {
		t.Fatalf("memory 1: %+v", mem)
	}
	if mem["part_number"] == "" || mem["serial_number"] == "" || mem["slot"] != "DIMM.Socket.A1" {
		t.Fatalf("memory 1 labels: %+v", mem)
	}
	if mem["max_speed_mhz"] != "2666" || mem["speed_mhz"] != "1866" {
		t.Fatalf("memory 1 speeds: %+v", mem)
	}
	if countMetric(out, "snmp_server_memory_info") != 24 {
		t.Fatalf("memory modules: got %d want 24", countMetric(out, "snmp_server_memory_info"))
	}

	drive, ok := findInfo(out, "snmp_server_drive_info", "id", "1")
	if !ok {
		t.Fatal("missing drive 1")
	}
	if drive["model"] != "INTEL SSDSC2BB12" || drive["serial_number"] == "" {
		t.Fatalf("drive 1: %+v", drive)
	}
	if drive["capacity_bytes"] != "119453777920" {
		t.Fatalf("drive capacity: %+v", drive)
	}

	psu, ok := findInfo(out, "snmp_server_powersupply_info", "id", "1")
	if !ok {
		t.Fatal("missing PSU 1")
	}
	if psu["capacity_watts"] != "900" {
		t.Fatalf("PSU capacity: %+v", psu)
	}

	if countMetric(out, "snmp_server_network_adapter_info") != 4 {
		t.Fatalf("network adapters: got %d want 4", countMetric(out, "snmp_server_network_adapter_info"))
	}
	if countMetric(out, "snmp_server_firmware_info") != 2 {
		t.Fatalf("firmware entries: got %d want 2", countMetric(out, "snmp_server_firmware_info"))
	}
	if countMetric(out, "snmp_server_storage_volume_info") != 1 {
		t.Fatalf("volumes: got %d want 1", countMetric(out, "snmp_server_storage_volume_info"))
	}
}

func TestDellR740NetworkAdapterMACAddresses(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadTestdataFixture(t, "fixtures/testdata/server/dell-poweredge-r740/inventory.raw.prom")
	out, err := e.Normalize(normalize.Request{
		VendorID:     "dell",
		ClientModule: "inventory",
		Identity:     normalize.ExtractIdentity(raw),
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}

	slot1, ok := findInfo(out, "snmp_server_network_adapter_info", "fqdd", "NIC.Slot.3-1")
	if !ok {
		t.Fatal("missing NIC.Slot.3-1")
	}
	if slot1["mac_address"] != "02:00:00:00:00:09" {
		t.Fatalf("NIC.Slot.3-1 mac: %+v", slot1)
	}

	slot2, ok := findInfo(out, "snmp_server_network_adapter_info", "fqdd", "NIC.Slot.3-2")
	if !ok {
		t.Fatal("missing NIC.Slot.3-2")
	}
	if slot2["mac_address"] != "02:00:00:00:00:0A" {
		t.Fatalf("NIC.Slot.3-2 mac: %+v", slot2)
	}
}

func TestDellTelemetryNormalization(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadFixture(t, "dell_telemetry.prom")
	out, err := e.Normalize(normalize.Request{
		VendorID:     "dell",
		ClientModule: "telemetry",
		Identity:     normalize.ExtractIdentity(raw),
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	v, ok := findGauge(out, "snmp_server_thermal_sensor_temperature", "sensor_name", "CPU1 Temp")
	if !ok || v != 73 {
		t.Fatalf("CPU1 Temp: got %v ok=%v", v, ok)
	}
	v, ok = findGauge(out, "snmp_server_powersupply_total_consumed_watts", "name", "System Board Pwr Consumption")
	if !ok || v != 280 {
		t.Fatalf("power watts: got %v ok=%v", v, ok)
	}
	if !hasMetric(out, "snmp_server_thermal_fan_speed_rpm") {
		t.Fatal("missing fan rpm metric")
	}
}

func TestHPETelemetryNormalization(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadFixture(t, "hp_telemetry.prom")
	out, err := e.Normalize(normalize.Request{
		VendorID:     "hpe",
		ClientModule: "telemetry",
		Identity:     normalize.Identity{ProductName: "ProLiant DL380 Gen10"},
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !hasMetric(out, "snmp_server_thermal_sensor_temperature") {
		t.Fatal("missing temperature")
	}
	v, ok := findGauge(out, "snmp_server_powersupply_total_consumed_watts", "", "")
	if !ok || v != 289 {
		t.Fatalf("power: got %v ok=%v", v, ok)
	}
}

func TestLenovoTelemetryNormalization(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadFixture(t, "lenovo_telemetry.prom")
	out, err := e.Normalize(normalize.Request{
		VendorID:     "lenovo",
		ClientModule: "telemetry",
		Identity:     normalize.Identity{ProductName: "ThinkSystem SR630 V2"},
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	v, ok := findGauge(out, "snmp_server_thermal_sensor_temperature", "sensor_name", "CPU 1 Temp")
	if !ok || v != 34 {
		t.Fatalf("CPU 1 Temp: got %v ok=%v", v, ok)
	}
	v, ok = findGauge(out, "snmp_server_thermal_fan_speed_rpm", "fan_name", "Fan 1 Front Tach")
	if !ok || v < 700 || v > 800 {
		t.Fatalf("Fan 1 Front RPM: got %v ok=%v want ~730", v, ok)
	}
	v, ok = findGauge(out, "snmp_server_powersupply_total_consumed_watts", "", "")
	if !ok || v != 169 {
		t.Fatalf("power: got %v ok=%v", v, ok)
	}
}

func TestCoverageReport(t *testing.T) {
	c := loadCatalog(t)
	report := c.CoverageReport()
	for _, vendor := range []string{"dell", "hpe", "lenovo"} {
		if report[vendor] == nil {
			t.Fatalf("missing vendor %s", vendor)
		}
		if !report[vendor]["snmp_server_thermal_sensor_temperature"] {
			t.Fatalf("%s missing temperature mapping", vendor)
		}
	}
}
