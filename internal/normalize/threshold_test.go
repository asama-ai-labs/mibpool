// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize_test

import (
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/normalize"
	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

func TestServerThresholds(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	run := func(vendor string, raw []promutil.Series) []promutil.Series {
		t.Helper()
		out, err := e.Normalize(normalize.Request{VendorID: vendor, ClientModule: "telemetry", Identity: normalize.ExtractIdentity(raw), Raw: raw})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	// Dell: tenths of a degree, like the reading; fans in RPM.
	dell := run("dell", loadTestdataFixture(t, "fixtures/testdata/server/dell-poweredge-r760/telemetry.raw.prom"))
	assertGauge(t, dell, "snmp_server_thermal_sensor_upper_threshold_critical", "sensor_name", "System Board Inlet Temp", 42)
	assertGauge(t, dell, "snmp_server_thermal_sensor_upper_threshold_noncritical", "sensor_name", "System Board Inlet Temp", 38)
	assertGauge(t, dell, "snmp_server_thermal_sensor_lower_threshold_critical", "sensor_name", "System Board Inlet Temp", -7)
	assertGauge(t, dell, "snmp_server_thermal_fan_lower_threshold_critical", "fan_name", "System Board Fan1A", 480)
	assertGauge(t, dell, "snmp_server_thermal_fan_lower_threshold_noncritical", "fan_name", "System Board Fan1A", 840)
	if _, ok := findGauge(dell, "snmp_server_thermal_sensor_upper_threshold_critical", "sensor_name", "GPU Temp 2"); ok {
		t.Fatal("dell: threshold published for a probe that reports none")
	}

	// Lenovo: string limits; "N/A" is no threshold.
	lenovo := run("lenovo", loadTestdataFixture(t, "fixtures/testdata/server/lenovo-thinksystem-sr630-v2/telemetry.raw.prom"))
	assertGauge(t, lenovo, "snmp_server_thermal_sensor_upper_threshold_critical", "sensor_name", "Ambient Temp", 47)
	assertGauge(t, lenovo, "snmp_server_thermal_sensor_upper_threshold_noncritical", "sensor_name", "Ambient Temp", 43)
	assertGauge(t, lenovo, "snmp_server_thermal_sensor_upper_threshold_fatal", "sensor_name", "Ambient Temp", 50)
	assertGauge(t, lenovo, "snmp_server_power_voltage_upper_threshold_critical", "name", "SysBrd 12V", 13.216)
	assertGauge(t, lenovo, "snmp_server_power_voltage_lower_threshold_critical", "name", "SysBrd 12V", 10.808)
	if _, ok := findGauge(lenovo, "snmp_server_thermal_sensor_lower_threshold_critical", "sensor_name", "Ambient Temp"); ok {
		t.Fatal("lenovo: N/A published as a threshold")
	}
	if _, ok := findGauge(lenovo, "snmp_server_power_voltage_upper_threshold_noncritical", "name", "SysBrd 12V"); ok {
		t.Fatal("lenovo: N/A voltage limit published")
	}

	// HPE: one threshold, level from cpqHeTemperatureThresholdType. The capture
	// only has caution(9) and 0, so two rows are changed to critical(15) and blowout(5).
	hpeRaw := loadTestdataFixture(t, "fixtures/testdata/server/hpe-proliant-dl380-gen10/telemetry.raw.prom")
	var hpe []promutil.Series
	for _, s := range hpeRaw {
		c := promutil.Series{Name: s.Name, Labels: s.Labels, Value: s.Value}
		if c.Name == "cpqHeTemperatureThresholdType" {
			switch c.Labels["cpqHeTemperatureIndex"] {
			case "2":
				c.Value = 15
			case "3":
				c.Value = 5
			}
		}
		hpe = append(hpe, c)
	}
	out := run("hpe", hpe)
	assertGauge(t, out, "snmp_server_thermal_sensor_upper_threshold_noncritical", "sensor_name", "01-Ambient", 42)
	assertGauge(t, out, "snmp_server_thermal_sensor_upper_threshold_critical", "sensor_name", "02-CPU", 70)
	// blowout(5) is a fan speed-up point, not a limit: no threshold series.
	for _, name := range []string{
		"snmp_server_thermal_sensor_upper_threshold_noncritical",
		"snmp_server_thermal_sensor_upper_threshold_critical",
		"snmp_server_thermal_sensor_upper_threshold_fatal",
	} {
		if _, ok := findGauge(out, name, "sensor_name", "03-CPU"); ok {
			t.Fatalf("hpe: blowout threshold published as %s", name)
		}
	}
	if _, ok := findGauge(out, "snmp_server_thermal_sensor_upper_threshold_noncritical", "sensor_name", "02-CPU"); ok {
		t.Fatal("hpe: critical threshold also published as noncritical")
	}
	for _, name := range []string{
		"snmp_server_thermal_sensor_upper_threshold_noncritical",
		"snmp_server_thermal_sensor_upper_threshold_critical",
	} {
		if _, ok := findGauge(out, name, "id", "96"); ok {
			t.Fatalf("hpe: %s published for a sensor with threshold 0", name)
		}
	}
	// Every temperature series carries a name, and the same one as its health series.
	assertGauge(t, out, "snmp_server_thermal_sensor_temperature", "sensor_name", "96-CPU", 36)
	if _, ok := findInfo(out, "snmp_server_thermal_sensor_health_info", "sensor_name", "96-CPU"); !ok {
		t.Fatal("hpe: health series not named like the reading")
	}
	if _, ok := findGauge(out, "snmp_server_thermal_sensor_temperature", "sensor_name", ""); ok {
		t.Fatal("hpe: unnamed temperature series")
	}
}
