// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/normalize"
	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

func TestDellStorageHealthMappings(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadTestdataFixture(t, "fixtures/testdata/server/dell-poweredge-r630/telemetry.raw.prom")
	out, err := e.Normalize(normalize.Request{
		VendorID:     "dell",
		ClientModule: "telemetry",
		Identity:     normalize.ExtractIdentity(raw),
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	drive, ok := findInfo(out, "snmp_server_drive_health_info", "id", "1")
	if !ok || drive["health"] != "OK" {
		t.Fatalf("drive health: %+v", drive)
	}
	ctrl, ok := findInfo(out, "snmp_server_storage_controller_health_info", "id", "1")
	if !ok || ctrl["health"] != "OK" {
		t.Fatalf("controller health: %+v", ctrl)
	}
	vol, ok := findInfo(out, "snmp_server_storage_volume_health_info", "id", "1")
	if !ok || vol["health"] != "OK" {
		t.Fatalf("volume health: %+v", vol)
	}
	if countMetric(out, "snmp_server_powersupply_redundancy_info") != 1 {
		t.Fatalf("powersupply redundancy count: %d", countMetric(out, "snmp_server_powersupply_redundancy_info"))
	}
	if countMetric(out, "snmp_server_network_adapter_health_info") == 0 {
		t.Fatal("expected network adapter health in telemetry")
	}
	if countMetric(out, "snmp_server_drive_state_info") == 0 {
		t.Fatal("expected drive state in telemetry")
	}
}

func TestHPEInventoryBIOS(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadTestdataFixture(t, "fixtures/testdata/server/hpe-proliant-dl380-gen10/inventory.raw.prom")
	out, err := e.Normalize(normalize.Request{
		VendorID:     "hpe",
		ClientModule: "inventory",
		Identity:     normalize.ExtractIdentity(raw),
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	bios, ok := findInfo(out, "snmp_server_bios_info", "", "")
	if !ok || !strings.Contains(bios["version"], "v3.34") {
		t.Fatalf("bios info: %+v", bios)
	}
}

func TestHPETelemetryChassisAndFans(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadTestdataFixture(t, "fixtures/testdata/server/hpe-proliant-dl380-gen10/telemetry.raw.prom")
	if len(raw) == 0 || strings.Contains(raw[0].Name, "unknown") {
		t.Skip("hpe telemetry fixture unavailable")
	}
	out, err := e.Normalize(normalize.Request{
		VendorID:     "hpe",
		ClientModule: "telemetry",
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	if countMetric(out, "snmp_server_chassis_health_info") == 0 {
		t.Fatal("missing snmp_server_chassis_health_info")
	}
	if countMetric(out, "snmp_server_powersupply_input_volts") != 2 {
		t.Fatalf("PSU input volts count: %d", countMetric(out, "snmp_server_powersupply_input_volts"))
	}
	v, ok := findGauge(out, "snmp_server_powersupply_input_volts", "id", "1")
	if !ok || v < 200 {
		t.Fatalf("PSU1 input volts: %v", v)
	}
}

func TestLenovoTelemetryHealthMappings(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadTestdataFixture(t, "fixtures/testdata/server/lenovo-thinksystem-sr630-v2/telemetry.raw.prom")
	out, err := e.Normalize(normalize.Request{
		VendorID:     "lenovo",
		ClientModule: "telemetry",
		Identity:     normalize.ExtractIdentity(raw),
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	if countMetric(out, "snmp_server_thermal_sensor_health_info") < 1 {
		t.Fatal("missing thermal sensor health")
	}
	if countMetric(out, "snmp_server_thermal_fan_health_info") < 1 {
		t.Fatal("missing fan health")
	}
	if countMetric(out, "snmp_server_powersupply_health_info") != 2 {
		t.Fatalf("PSU health count: %d", countMetric(out, "snmp_server_powersupply_health_info"))
	}
}

func TestLenovoPowerVoltageMetrics(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadTestdataFixture(t, "fixtures/testdata/server/lenovo-thinksystem-sr630-v2/telemetry.raw.prom")
	out, err := e.Normalize(normalize.Request{
		VendorID:     "lenovo",
		ClientModule: "telemetry",
		Identity:     normalize.ExtractIdentity(raw),
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	if countMetric(out, "snmp_server_power_voltage_info") != 4 {
		t.Fatalf("voltage info count: %d", countMetric(out, "snmp_server_power_voltage_info"))
	}
	v, ok := findGauge(out, "snmp_server_power_voltage_output", "name", "SysBrd 12V")
	if !ok || math.Abs(v-12.096) > 0.01 {
		t.Fatalf("12V output: %v", v)
	}
	health, ok := findInfo(out, "snmp_server_power_voltage_health_info", "name", "SysBrd 12V")
	if !ok || health["health"] != "OK" {
		t.Fatalf("12V health: %+v", health)
	}
}

func TestDellPowerVoltageMetrics(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadTestdataFixture(t, "fixtures/testdata/server/dell-poweredge-r740/telemetry.raw.prom")
	if countRawMetric(raw, "voltageProbeReading") == 0 {
		t.Skip("dell voltage fixture unavailable")
	}
	out, err := e.Normalize(normalize.Request{
		VendorID:     "dell",
		ClientModule: "telemetry",
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	if countMetric(out, "snmp_server_power_voltage_info") < 1 {
		t.Fatal("missing snmp_server_power_voltage_info")
	}
	if countMetric(out, "snmp_server_power_voltage_output") < 1 {
		t.Fatal("missing snmp_server_power_voltage_output")
	}
}

func countRawMetric(raw []promutil.Series, name string) int {
	n := 0
	for _, s := range raw {
		if s.Name == name {
			n++
		}
	}
	return n
}

func TestLenovoInventoryBIOS(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadTestdataFixture(t, "fixtures/testdata/server/lenovo-thinksystem-sr630-v2/inventory.raw.prom")
	out, err := e.Normalize(normalize.Request{
		VendorID:     "lenovo",
		ClientModule: "inventory",
		Identity:     normalize.ExtractIdentity(raw),
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	bios, ok := findInfo(out, "snmp_server_bios_info", "", "")
	if !ok || bios["version"] != "AFE122G 1.50" {
		t.Fatalf("bios info: %+v", bios)
	}
}

func TestHPETotalPowerNameNotWattValue(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadTestdataFixture(t, "fixtures/testdata/server/hpe-proliant-dl380a-gen11/telemetry.raw.prom")
	out, err := e.Normalize(normalize.Request{
		VendorID:     "hpe",
		ClientModule: "telemetry",
		Identity:     normalize.Identity{ProductName: "ProLiant DL380a Gen11"},
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	v, ok := findGauge(out, "snmp_server_powersupply_total_consumed_watts", "", "")
	if !ok || v != 863 {
		t.Fatalf("total power watts: got %v ok=%v", v, ok)
	}
	for _, s := range out {
		if s.Name != "snmp_server_powersupply_total_consumed_watts" {
			continue
		}
		if s.Labels["name"] == "863" || s.Labels["name"] == fmt.Sprintf("%g", v) {
			t.Fatalf("name label must not echo watt value: %+v", s.Labels)
		}
	}
}

func TestLenovoTotalPowerNameNotWattValue(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadTestdataFixture(t, "fixtures/testdata/server/lenovo-thinksystem-sr630-v2/telemetry.raw.prom")
	out, err := e.Normalize(normalize.Request{
		VendorID:     "lenovo",
		ClientModule: "telemetry",
		Identity:     normalize.ExtractIdentity(raw),
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	v, ok := findGauge(out, "snmp_server_powersupply_total_consumed_watts", "", "")
	if !ok || v != 169 {
		t.Fatalf("total power watts: got %v ok=%v", v, ok)
	}
	for _, s := range out {
		if s.Name != "snmp_server_powersupply_total_consumed_watts" {
			continue
		}
		if s.Labels["name"] == "169" || s.Labels["name"] == fmt.Sprintf("%g", v) {
			t.Fatalf("name label must not echo watt value: %+v", s.Labels)
		}
	}
}

func TestLenovoNetworkAdapterLinkStatus(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := []promutil.Series{
		{Name: "adapterGenericIndex", Labels: map[string]string{"adapterGenericIndex": "7", "adapterGenericVPDProdName": "Broadcom 57508 100GbE"}, Value: 7},
		{Name: "adapterGenericVPDProdName", Labels: map[string]string{"adapterGenericIndex": "7", "adapterGenericVPDProdName": "Broadcom 57508 100GbE"}, Value: 1},
		{Name: "adapterGenericLocation", Labels: map[string]string{"adapterGenericIndex": "7", "adapterGenericLocation": "0000:01:00.0", "adapterGenericVPDProdName": "Broadcom 57508 100GbE"}, Value: 1},
		{Name: "adapterNetworkPortPhyPortLinkStatus", Labels: map[string]string{"adapterGenericIndex": "7", "adapterNetworkPortPhyPortLinkStatus": "Up", "adapterGenericVPDProdName": "Broadcom 57508 100GbE"}, Value: 1},
	}
	out, err := e.Normalize(normalize.Request{
		VendorID:     "lenovo",
		ClientModule: "pcie",
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	nic, ok := findInfo(out, "snmp_server_network_adapter_info", "id", "7")
	if !ok {
		t.Fatal("missing network adapter id=7")
	}
	if nic["connection_status"] != "Up" {
		t.Fatalf("connection_status: got %q want Up", nic["connection_status"])
	}
	if nic["pci_location"] != "0000:01:00.0" {
		t.Fatalf("pci_location: %+v", nic)
	}
}

func TestDellHealthStatus2IsUnknown(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := []promutil.Series{
		{Name: "globalSystemStatus_info", Labels: map[string]string{"globalSystemStatus": "2"}, Value: 1},
	}
	out, err := e.Normalize(normalize.Request{
		VendorID:     "dell",
		ClientModule: "telemetry",
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	ch, ok := findInfo(out, "snmp_server_chassis_health_info", "", "")
	if !ok || ch["health"] != "Unknown" {
		t.Fatalf("Dell status 2 health: %+v", ch)
	}
}

func TestDellPCIeHexDecodeAndDriveLife(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	inv := loadTestdataFixture(t, "fixtures/testdata/server/dell-poweredge-r760/inventory.raw.prom")
	out, err := e.Normalize(normalize.Request{
		VendorID:     "dell",
		ClientModule: "inventory",
		Identity:     normalize.ExtractIdentity(inv),
		Raw:          inv,
	})
	if err != nil {
		t.Fatal(err)
	}
	pcie, ok := findInfo(out, "snmp_server_pcie_device_info", "id", "5")
	if !ok {
		t.Fatal("missing pcie device id=5")
	}
	if pcie["name"] != "AD102GL [L40S]" {
		t.Fatalf("pcie name hex decode: %+v", pcie)
	}
	if pcie["fqdd"] != "Video.Slot.7-1" {
		t.Fatalf("pcie fqdd hex decode: %+v", pcie)
	}

	tel := loadTestdataFixture(t, "fixtures/testdata/server/dell-poweredge-r760/telemetry.raw.prom")
	tout, err := e.Normalize(normalize.Request{
		VendorID:     "dell",
		ClientModule: "telemetry",
		Identity:     normalize.ExtractIdentity(tel),
		Raw:          tel,
	})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := findGauge(tout, "snmp_server_drive_predicted_media_life_percent", "id", "1"); !ok || v != 100 {
		t.Fatalf("drive life id=1: ok=%v v=%v", ok, v)
	}
	if countMetric(tout, "snmp_server_pcie_device_health_info") == 0 {
		t.Fatal("expected pcie health series in telemetry")
	}
}

func TestHPEPSUWattsAndSSDLifeInvert(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadTestdataFixture(t, "fixtures/testdata/server/hpe-proliant-dl360-gen10/telemetry.raw.prom")
	out, err := e.Normalize(normalize.Request{
		VendorID:     "hpe",
		ClientModule: "telemetry",
		Identity:     normalize.Identity{ProductName: "ProLiant DL360 Gen10"},
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := findGauge(out, "snmp_server_powersupply_output_watts", "id", "1"); !ok || v <= 0 {
		t.Fatalf("psu output watts: ok=%v v=%v", ok, v)
	}
	// endurance used 89 → remaining 11
	if v, ok := findGauge(out, "snmp_server_drive_predicted_media_life_percent", "id", "1"); !ok || v != 11 {
		t.Fatalf("ssd remaining life: ok=%v v=%v", ok, v)
	}
	// FanSpeed=2 is enum-like; omit_lte:4 should drop percent series on this host
	if countMetric(out, "snmp_server_thermal_fan_speed_percent") != 0 {
		t.Fatalf("expected no fan percent for enum-like FanSpeed values")
	}

	inv := loadTestdataFixture(t, "fixtures/testdata/server/hpe-proliant-dl360-gen10/inventory.raw.prom")
	iout, err := e.Normalize(normalize.Request{
		VendorID:     "hpe",
		ClientModule: "inventory",
		Identity:     normalize.Identity{ProductName: "ProLiant DL360 Gen10"},
		Raw:          inv,
	})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := findGauge(iout, "snmp_server_powersupply_power_capacity_watts", "id", "1"); !ok || v != 800 {
		t.Fatalf("psu capacity: ok=%v v=%v", ok, v)
	}
}

func TestLenovoFuelGaugeDomains(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	raw := loadTestdataFixture(t, "fixtures/testdata/server/lenovo-thinksystem-sr630-v2/telemetry.raw.prom")
	out, err := e.Normalize(normalize.Request{
		VendorID:     "lenovo",
		ClientModule: "telemetry",
		Identity:     normalize.Identity{ProductName: "ThinkSystem SR630 V2"},
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := findGauge(out, "snmp_server_power_domain_consumed_watts", "domain", "cpu"); !ok || v != 72 {
		t.Fatalf("cpu domain watts: ok=%v v=%v", ok, v)
	}
	if v, ok := findGauge(out, "snmp_server_thermal_fan_speed_percent", "id", "1"); !ok || v != 29 {
		t.Fatalf("fan percent: ok=%v v=%v", ok, v)
	}

	inv := loadTestdataFixture(t, "fixtures/testdata/server/lenovo-thinksystem-sr630-v2/inventory.raw.prom")
	iout, err := e.Normalize(normalize.Request{
		VendorID:     "lenovo",
		ClientModule: "inventory",
		Identity:     normalize.Identity{ProductName: "ThinkSystem SR630 V2"},
		Raw:          inv,
	})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := findGauge(iout, "snmp_server_powersupply_power_capacity_watts", "", ""); !ok || v != 2160 {
		t.Fatalf("available capacity: ok=%v v=%v", ok, v)
	}
}
