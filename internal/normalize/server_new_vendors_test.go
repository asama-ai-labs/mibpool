// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize_test

import (
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/normalize"
	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

// The supermicro and server_generic packs are checked against synthetic scrapes
// (testdata/synthetic/server-*): walks written from the MIBs and replayed through
// snmp_exporter. They pin the pack wiring, not device behaviour.

func srvNormalize(t *testing.T, e *normalize.Engine, vendor, module string) []promutil.Series {
	t.Helper()
	return normalizeModule(t, e, vendor, module, syntheticDir+"server-"+vendor+"/"+module+".raw.prom")
}

func srvIndexOf(list []string, id string) int {
	for i, v := range list {
		if v == id {
			return i
		}
	}
	return -1
}

func TestSrvVendorCandidates(t *testing.T) {
	c := loadCatalog(t)

	// X11+ BMCs report the ATEN enterprise OID.
	if got := c.VendorCandidates("1.3.6.1.4.1.21317"); len(got) == 0 || got[0] != "supermicro" {
		t.Fatalf("21317 candidates = %v, want supermicro first", got)
	}
	// Claimed server vendors keep their packs first.
	for oid, want := range map[string]string{
		"1.3.6.1.4.1.674.10892.5": "dell",
		"1.3.6.1.4.1.232.9.4.10":  "hpe",
		"1.3.6.1.4.1.19046.11.1":  "lenovo",
	} {
		if got := c.VendorCandidates(oid); len(got) == 0 || got[0] != want {
			t.Errorf("%s candidates = %v, want %s first", oid, got, want)
		}
	}
	// X9/X10 BMCs report the net-snmp OID: supermicro (25) is tried before
	// server_generic (30) as fallbacks.
	got := c.VendorCandidates("1.3.6.1.4.1.8072.3.2.10")
	sm, gen := srvIndexOf(got, "supermicro"), srvIndexOf(got, "server_generic")
	if sm < 0 || gen < 0 || sm > gen {
		t.Fatalf("net-snmp candidates = %v, want supermicro before server_generic", got)
	}
	for _, id := range got {
		if p := c.Vendors[id].Profile; p.Fallback > 0 && p.Fallback < 25 && srvIndexOf(got, id) > sm {
			t.Errorf("fallback %s (%d) ordered after supermicro: %v", id, p.Fallback, got)
		}
	}
	gp := c.Vendors["server_generic"].Profile
	if gp.Fallback != 30 || gp.RequiresOID != "1.3.6.1.2.1.99.1.1" || len(gp.SysObjectIDs) != 0 {
		t.Errorf("server_generic profile = %+v", gp)
	}
	if p := c.Vendors["supermicro"].Profile; p.RequiresOID != "1.3.6.1.4.1.21317.1.3.1" {
		t.Errorf("supermicro requires_oid = %q", p.RequiresOID)
	}
}

func TestSrvSupermicroTelemetry(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := srvNormalize(t, e, "supermicro", "telemetry")

	// ATEN sensorTable: kind from the sensor name, string readings parsed.
	assertGauge(t, tel, "snmp_server_thermal_sensor_temperature", "sensor_name", "CPU1 Temp", 48)
	assertGauge(t, tel, "snmp_server_thermal_sensor_upper_threshold_critical", "sensor_name", "CPU1 Temp", 100)
	assertGauge(t, tel, "snmp_server_thermal_sensor_lower_threshold_noncritical", "sensor_name", "System Temp", -5)
	assertGauge(t, tel, "snmp_server_thermal_fan_speed_rpm", "fan_name", "FAN1", 8400)
	assertGauge(t, tel, "snmp_server_thermal_fan_speed_rpm", "fan_name", "FAN2", 0) // stopped fan kept
	assertGauge(t, tel, "snmp_server_thermal_fan_lower_threshold_critical", "fan_name", "FAN1", 500)
	assertGauge(t, tel, "snmp_server_power_voltage_output", "name", "12V", 12.192)
	assertGauge(t, tel, "snmp_server_power_voltage_upper_threshold_fatal", "name", "3.3VCC", 3.642)
	// Absent sensor (reads 0) is dropped; discrete PS status is not a voltage.
	if _, ok := findGauge(tel, "snmp_server_thermal_sensor_temperature", "sensor_name", "M2NVMeSSD Temp"); ok {
		t.Error("zero temperature published")
	}
	if _, ok := findGauge(tel, "snmp_server_power_voltage_output", "name", "PS1 Status"); ok {
		t.Error("PS1 Status classified as a voltage")
	}
	// ATEN sensors: CPU1, System; PSU1 Temp1/2; SUPERMICRO-HEALTH-MIB CPU Temperature.
	if n := countMetric(tel, "snmp_server_thermal_sensor_temperature"); n != 5 {
		t.Errorf("temperature count = %d, want 5", n)
	}
	if n := countMetric(tel, "snmp_server_power_voltage_output"); n != 4 {
		t.Errorf("voltage count = %d, want 4", n)
	}
	assertLabels(t, tel, "snmp_server_intrusion_info", "id", "30", map[string]string{
		"location": "Chassis Intru", "status": "HardwareIntrusion"})

	// psuTable
	assertLabels(t, tel, "snmp_server_powersupply_health_info", "id", "1", map[string]string{"name": "PSU1", "health": "OK"})
	assertLabels(t, tel, "snmp_server_powersupply_health_info", "id", "2", map[string]string{"health": "Critical"})
	assertGauge(t, tel, "snmp_server_powersupply_input_volts", "id", "1", 230)
	assertGauge(t, tel, "snmp_server_powersupply_input_watts", "id", "1", 86)
	assertGauge(t, tel, "snmp_server_powersupply_output_watts", "id", "1", 74)
	assertGauge(t, tel, "snmp_server_power_sensor_amperes", "id", "psu1.input", 0.375)
	assertGauge(t, tel, "snmp_server_thermal_fan_speed_rpm", "fan_name", "PSU1 Fan1", 6368)
	if _, ok := findGauge(tel, "snmp_server_thermal_fan_speed_rpm", "fan_name", "PSU1 Fan2"); ok {
		t.Error("absent PSU fan (0 RPM) published")
	}

	// RAID drive / volume state
	assertLabels(t, tel, "snmp_server_drive_health_info", "id", "1", map[string]string{"health": "OK"})
	assertLabels(t, tel, "snmp_server_drive_health_info", "id", "2", map[string]string{"health": "Warning"})
	assertLabels(t, tel, "snmp_server_storage_volume_health_info", "id", "1", map[string]string{
		"name": "os_mirror", "health": "Warning"})

	// SUPERMICRO-HEALTH-MIB: typed table (mV voltages), status and rollup.
	assertGauge(t, tel, "snmp_server_thermal_sensor_temperature", "id", "sm1", 52)
	assertGauge(t, tel, "snmp_server_power_voltage_output", "id", "sm2", 1.82)
	assertGauge(t, tel, "snmp_server_power_voltage_upper_threshold_critical", "id", "sm2", 1.95)
	assertLabels(t, tel, "snmp_server_thermal_fan_health_info", "id", "sm3", map[string]string{
		"fan_name": "Fan5", "health": "Critical"})
	assertLabels(t, tel, "snmp_server_chassis_health_info", "", "", map[string]string{"health": "Critical"})
}

func TestSrvSupermicroInventory(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	inv := srvNormalize(t, e, "supermicro", "inventory")

	if n := countMetric(inv, "snmp_server_system_info"); n != 1 {
		t.Fatalf("system_info count = %d", n)
	}
	// productName is empty: model falls back to the part number.
	assertLabels(t, inv, "snmp_server_system_info", "", "", map[string]string{
		"manufacturer": "Supermicro", "model": "SYS-1029U-TRT", "sku": "SYS-1029U-TRT",
		"serial_number": "S123456789012"})
	assertLabels(t, inv, "snmp_server_bmc_info", "", "", map[string]string{"firmware_version": "1.74.11"})
	assertAbsentLabel(t, inv, "snmp_server_bmc_info", "major")
	assertLabels(t, inv, "snmp_server_bios_info", "", "", map[string]string{"version": "3.8a", "release_date": "07/28/2025"})
	assertLabels(t, inv, "snmp_server_chassis_info", "", "", map[string]string{
		"model": "CSE-819UTS-R1K02P-T", "service_tag": "C8190LK00AB1234", "asset_tag": "ASSET-0042"})
	assertLabels(t, inv, "snmp_server_component_fru_info", "id", "board", map[string]string{
		"name": "X11DPU", "serial_number": "OM00ABC12345"})
	assertLabels(t, inv, "snmp_server_processor_info", "id", "1", map[string]string{
		"total_cores": "20", "speed_mhz": "2100"})
	assertLabels(t, inv, "snmp_server_memory_info", "id", "2", map[string]string{
		"slot": "P2-DIMMA1", "capacity_mib": "32768", "speed_mhz": "2666"})
	assertLabels(t, inv, "snmp_server_powersupply_info", "id", "1", map[string]string{"serial_number": "P1000000000001"})
	assertLabels(t, inv, "snmp_server_storage_controller_info", "id", "1", map[string]string{
		"name": "AVAGO 3108 MegaRAID", "firmware_version": "4.680.00-8561"})
	if n := countMetric(inv, "snmp_server_drive_info"); n != 2 {
		t.Errorf("drive_info count = %d", n)
	}
}

func TestSrvGenericTelemetry(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := srvNormalize(t, e, "server_generic", "telemetry")

	// precision 1: 452 -> 45.2
	assertGauge(t, tel, "snmp_server_thermal_sensor_temperature", "sensor_name", "CPU0_Temp", 45.2)
	// empty entPhysicalName falls back to entPhysicalDescr
	assertGauge(t, tel, "snmp_server_thermal_sensor_temperature", "sensor_name", "Inlet temperature", 24)
	assertGauge(t, tel, "snmp_server_thermal_fan_speed_rpm", "fan_name", "Fan0_Tach", 9120)
	// scale milli(8): 12096 -> 12.096 V
	assertGauge(t, tel, "snmp_server_power_voltage_output", "name", "P12V", 12.096)
	assertGauge(t, tel, "snmp_server_power_voltage_output", "name", "P3V3", 3.3)
	assertGauge(t, tel, "snmp_server_power_sensor_watts", "name", "PSU1_Input_Power", 245)
	assertGauge(t, tel, "snmp_server_power_sensor_amperes", "name", "PSU1_Input_Current", 1.15)
	// scale yocto(1) has no factor: dropped, not published in the wrong unit.
	if _, ok := findGauge(tel, "snmp_server_thermal_sensor_temperature", "sensor_name", "Odd_Scale"); ok {
		t.Error("yocto-scaled sensor published")
	}
	assertLabels(t, tel, "snmp_server_thermal_sensor_health_info", "id", "28", map[string]string{"health": "Unknown"})
	assertLabels(t, tel, "snmp_server_thermal_sensor_health_info", "id", "20", map[string]string{"health": "OK"})
	// ENTITY-STATE entStateOper on PSU entities
	assertLabels(t, tel, "snmp_server_powersupply_health_info", "id", "10", map[string]string{"name": "PSU1", "health": "OK"})
	assertLabels(t, tel, "snmp_server_powersupply_health_info", "id", "11", map[string]string{"name": "PSU2", "health": "Critical"})
	assertAbsentLabel(t, tel, "snmp_server_powersupply_health_info", "class")
}

func TestSrvGenericInventory(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	inv := srvNormalize(t, e, "server_generic", "inventory")

	if n := countMetric(inv, "snmp_server_system_info"); n != 1 {
		t.Fatalf("system_info count = %d", n)
	}
	// entPhysicalModelName is empty: model falls back to entPhysicalDescr.
	assertLabels(t, inv, "snmp_server_system_info", "", "", map[string]string{
		"manufacturer": "Example Systems", "model": "Server chassis", "serial_number": "CH0001234"})
	assertAbsentLabel(t, inv, "snmp_server_system_info", "descr")
	assertLabels(t, inv, "snmp_server_chassis_info", "", "", map[string]string{"asset_tag": "ASSET-7", "name": "Chassis"})
	if n := countMetric(inv, "snmp_server_powersupply_info"); n != 2 {
		t.Errorf("powersupply_info count = %d", n)
	}
	assertLabels(t, inv, "snmp_server_powersupply_info", "id", "10", map[string]string{
		"part_number": "PWS-1K", "serial_number": "PSU00001"})
	// Sensors are not FRUs; chassis and the two PSUs are.
	if n := countMetric(inv, "snmp_server_component_fru_info"); n != 3 {
		t.Errorf("component_fru_info count = %d", n)
	}
	if n := countMetric(inv, "snmp_server_firmware_info"); n != 3 {
		t.Errorf("firmware_info count = %d", n)
	}
}
