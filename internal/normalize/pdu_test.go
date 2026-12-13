// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize_test

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/normalize"
	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

func TestPDUNormalization(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)

	vendor, ok := c.VendorForSysObjectID("1.3.6.1.4.1.19536.16")
	if !ok || vendor != "panduit_pdu" {
		t.Fatalf("sysObjectID .19536.16 -> %q ok=%v", vendor, ok)
	}
	vendor, ok = c.VendorForSysObjectID("1.3.6.1.4.1.19536.10")
	if !ok || vendor != "panduit_g5" {
		t.Fatalf("sysObjectID .19536.10 -> %q ok=%v", vendor, ok)
	}

	raritanTel := normalizeModule(t, e, "raritan_px", "telemetry", "fixtures/testdata/pdu/raritan-px3-5730-v2/telemetry.raw.prom")
	assertGauge(t, raritanTel, "snmp_pdu_outlet_current_amperes", "id", "1", 0.317)
	assertGauge(t, raritanTel, "snmp_pdu_outlet_voltage_volts", "id", "1", 230)
	assertGauge(t, raritanTel, "snmp_pdu_outlet_power_watts", "id", "1", 71)
	assertGauge(t, raritanTel, "snmp_pdu_outlet_power_factor", "id", "1", 0.97)
	assertGauge(t, raritanTel, "snmp_pdu_outlet_energy_kwh", "id", "1", 13859.949)
	assertGauge(t, raritanTel, "snmp_pdu_phase_voltage_volts", "id", "1", 230)
	assertGauge(t, raritanTel, "snmp_pdu_phase_voltage_volts", "id", "2", 231)
	assertGauge(t, raritanTel, "snmp_pdu_phase_voltage_volts", "id", "3", 232)
	assertGauge(t, raritanTel, "snmp_pdu_inlet_voltage_volts", "id", "1", 399)
	if countMetric(raritanTel, "snmp_pdu_outlet_lifetime_energy_kwh") != 0 {
		t.Fatal("raritan emitted lifetime energy")
	}

	raritanInv := normalizeModule(t, e, "raritan_px", "inventory", "fixtures/testdata/pdu/raritan-px3-5730-v2/inventory.raw.prom")
	info, ok := findInfo(raritanInv, "snmp_pdu_system_info", "model", "PX3-5730-V2")
	if !ok {
		t.Fatal("missing raritan model")
	}
	if info["firmware_version"] != "3.3.10.5-43736" {
		t.Fatalf("firmware %q", info["firmware_version"])
	}
	outlet, ok := findInfo(raritanInv, "snmp_pdu_outlet_info", "id", "1")
	if !ok || outlet["name"] != "1" || outlet["rated_amps"] != "16" || outlet["phase_id"] != "1" || outlet["breaker_id"] != "1" || outlet["receptacle"] != "c19" || outlet["switchable"] != "true" {
		t.Fatalf("outlet 1: %+v", outlet)
	}
	outlet7, ok := findInfo(raritanInv, "snmp_pdu_outlet_info", "id", "7")
	if !ok || outlet7["phase_id"] != "2" || outlet7["breaker_id"] != "2" || outlet7["receptacle"] != "c19" {
		t.Fatalf("outlet 7: %+v", outlet7)
	}
	outlet13, ok := findInfo(raritanInv, "snmp_pdu_outlet_info", "id", "13")
	if !ok || outlet13["phase_id"] != "3" || outlet13["breaker_id"] != "3" || outlet13["receptacle"] != "c19" {
		t.Fatalf("outlet 13: %+v", outlet13)
	}
	outlet10, ok := findInfo(raritanInv, "snmp_pdu_outlet_info", "id", "10")
	if !ok || outlet10["rated_amps"] != "10" || outlet10["receptacle"] != "c13" || outlet10["phase_id"] != "2" {
		t.Fatalf("outlet 10: %+v", outlet10)
	}
	breaker, ok := findInfo(raritanInv, "snmp_pdu_breaker_info", "id", "1")
	if !ok || breaker["name"] != "C1" || breaker["rated_amps"] != "16" || breaker["phase_id"] != "1" || breaker["pole_type"] != "single" {
		t.Fatalf("breaker 1: %+v", breaker)
	}
	breaker2, ok := findInfo(raritanInv, "snmp_pdu_breaker_info", "id", "2")
	if !ok || breaker2["phase_id"] != "2" {
		t.Fatalf("breaker 2: %+v", breaker2)
	}
	raritanRaw := loadTestdataFixture(t, "fixtures/testdata/pdu/raritan-px3-5730-v2/inventory.raw.prom")
	neutralFirst := append([]promutil.Series{{
		Name: "overCurrentProtectorPoleLine",
		Labels: map[string]string{
			"pduId":                         "1",
			"overCurrentProtectorIndex":     "1",
			"overCurrentProtectorPoleIndex": "2",
		},
		Value: 4,
	}}, raritanRaw...)
	neutralOut, err := e.Normalize(normalize.Request{VendorID: "raritan_px", ClientModule: "inventory", Identity: normalize.ExtractIdentity(neutralFirst), Raw: neutralFirst})
	if err != nil {
		t.Fatal(err)
	}
	neutralBreaker, ok := findInfo(neutralOut, "snmp_pdu_breaker_info", "id", "1")
	if !ok || neutralBreaker["phase_id"] != "1" {
		t.Fatalf("neutral pole became breaker phase: %+v", neutralBreaker)
	}
	phase, ok := findInfo(raritanInv, "snmp_pdu_phase_info", "id", "1")
	if !ok || phase["name"] != "L1" || phase["rated_amps"] != "32" {
		t.Fatalf("phase 1: %+v", phase)
	}
	for _, id := range []string{"2", "3"} {
		p, ok := findInfo(raritanInv, "snmp_pdu_phase_info", "id", id)
		if !ok || p["rated_amps"] != "32" {
			t.Fatalf("phase %s: %+v", id, p)
		}
	}
	if _, ok := findInfo(raritanInv, "snmp_pdu_phase_info", "id", "4"); ok {
		t.Fatal("neutral pole published as a phase")
	}
	if info["rated_amps"] != "32" || info["rated_voltage"] != "" || info["rated_power"] != "" || info["rated_voltage_min"] != "380" || info["rated_voltage_max"] != "415" || info["rated_va_min"] != "21100" || info["rated_va_max"] != "23000" {
		t.Fatalf("nameplate: %+v", info)
	}
	inlet, ok := findInfo(raritanInv, "snmp_pdu_inlet_info", "id", "1")
	if !ok || inlet["input_type"] != "wye" {
		t.Fatalf("raritan inlet: %+v", inlet)
	}
	sw, ok := findInfo(raritanTel, "snmp_pdu_outlet_power_info", "id", "1")
	if !ok || sw["status"] != "on" || countMetric(raritanTel, "snmp_pdu_outlet_power_info") != 36 {
		t.Fatalf("raritan outlet power: %+v count check failed", sw)
	}
	assertUniformDigits(t, loadTestdataFixture(t, "fixtures/testdata/pdu/raritan-px3-5730-v2/inventory.raw.prom"))

	e42Tel := normalizeModule(t, e, "panduit_pdu", "telemetry", "fixtures/testdata/pdu/panduit-e42g05l/telemetry.raw.prom")
	assertGauge(t, e42Tel, "snmp_pdu_outlet_current_amperes", "id", "1", 0.21)
	assertGauge(t, e42Tel, "snmp_pdu_outlet_voltage_volts", "id", "1", 229.9)
	assertGauge(t, e42Tel, "snmp_pdu_outlet_power_watts", "id", "1", 28.5)
	assertGauge(t, e42Tel, "snmp_pdu_outlet_power_factor", "id", "1", 0.568)
	assertGauge(t, e42Tel, "snmp_pdu_inlet_current_amperes", "id", "1", 4.06)
	assertGauge(t, e42Tel, "snmp_pdu_inlet_power_watts", "id", "1", 727.2)

	e42Inv := normalizeModule(t, e, "panduit_pdu", "inventory", "fixtures/testdata/pdu/panduit-e42g05l/inventory.raw.prom")
	e42Info, ok := findInfo(e42Inv, "snmp_pdu_system_info", "model", "E42G05L")
	if !ok || e42Info["manufacturer"] != "Panduit" || e42Info["rated_va_min"] != "17300" || e42Info["rated_va_max"] != "17300" || e42Info["rated_amps"] != "24" || e42Info["rated_voltage_min"] != "416" || e42Info["rated_voltage_max"] != "416" {
		t.Fatalf("e42 manufacturer: %+v", e42Info)
	}
	e42Outlet, ok := findInfo(e42Inv, "snmp_pdu_outlet_info", "id", "1")
	if !ok || e42Outlet["rated_amps"] != "10" || e42Outlet["receptacle"] != "c13_c15" || e42Outlet["switchable"] != "true" || e42Outlet["breaker_id"] != "1" {
		t.Fatalf("e42 outlet 1: %+v", e42Outlet)
	}
	e42Outlet2, ok := findInfo(e42Inv, "snmp_pdu_outlet_info", "id", "2")
	if !ok || e42Outlet2["rated_amps"] != "16" || e42Outlet2["receptacle"] != "c13_c15_c19" {
		t.Fatalf("e42 outlet 2: %+v", e42Outlet2)
	}
	e42Phase, ok := findInfo(e42Inv, "snmp_pdu_phase_info", "id", "1")
	if !ok || e42Phase["rated_amps"] != "24" {
		t.Fatalf("e42 phase 1: %+v", e42Phase)
	}

	p36Inv := normalizeModule(t, e, "panduit_g5", "inventory", "fixtures/testdata/pdu/panduit-p36e09m/inventory.raw.prom")
	if _, ok := findInfo(p36Inv, "snmp_pdu_system_info", "model", "P36E09M"); !ok {
		t.Fatal("missing P36E09M")
	}
	p36Raw := loadTestdataFixture(t, "fixtures/testdata/pdu/panduit-p36e09m/inventory.raw.prom")
	p36Raw = append(p36Raw, promutil.Series{Name: "sysName", Labels: map[string]string{"sysName": "pdu-lab-1"}, Value: 1})
	p36Named, err := e.Normalize(normalize.Request{VendorID: "panduit_g5", ClientModule: "inventory", Identity: normalize.ExtractIdentity(p36Raw), Raw: p36Raw})
	if err != nil {
		t.Fatal(err)
	}
	p36Info, ok := findInfo(p36Named, "snmp_pdu_system_info", "model", "P36E09M")
	if !ok || p36Info["hostname"] != "pdu-lab-1" || p36Info["pdu_id"] != "1" || p36Info["manufacturer"] != "Panduit" || p36Info["hw_rev"] != "1.5" || p36Info["rating"] != "346-415V, 32A, 22.0kVA, 50/60Hz" || p36Info["rated_voltage"] != "" || p36Info["rated_power"] != "" || p36Info["rated_amps"] != "32" || p36Info["rated_voltage_min"] != "346" || p36Info["rated_voltage_max"] != "415" || p36Info["rated_va_min"] != "22000" || p36Info["rated_va_max"] != "22000" {
		t.Fatalf("g5 system info: %+v", p36Info)
	}
	b1, ok := findInfo(p36Inv, "snmp_pdu_breaker_info", "id", "1")
	if !ok || b1["name"] != "B1" || b1["pole_type"] != "single" || b1["rated_amps"] != "16" || b1["phase_id"] != "1" || b1["outlet_count"] != "6" {
		t.Fatalf("breaker 1: %+v", b1)
	}
	b2, ok := findInfo(p36Inv, "snmp_pdu_breaker_info", "id", "2")
	if !ok || b2["phase_id"] != "2" {
		t.Fatalf("breaker 2 phase: %+v", b2)
	}
	b4, ok := findInfo(p36Inv, "snmp_pdu_breaker_info", "id", "4")
	if !ok || b4["phase_id"] != "1" {
		t.Fatalf("breaker 4 phase: %+v", b4)
	}
	if countMetric(p36Inv, "snmp_pdu_breaker_info") != 6 {
		t.Fatalf("g5 breaker inventory: %d", countMetric(p36Inv, "snmp_pdu_breaker_info"))
	}
	if _, ok := findInfo(p36Inv, "snmp_pdu_breaker_info", "id", "7"); ok {
		t.Fatal("empty breaker slot 7 published")
	}
	p36Phase, ok := findInfo(p36Inv, "snmp_pdu_phase_info", "id", "1")
	if !ok || p36Phase["name"] != "L1-N" || p36Phase["rated_amps"] != "32" {
		t.Fatalf("g5 phase 1: %+v", p36Phase)
	}
	p36Outlet, ok := findInfo(p36Inv, "snmp_pdu_outlet_info", "id", "1")
	if !ok || p36Outlet["name"] != "OUTLET 1" || p36Outlet["receptacle"] != "c19" || p36Outlet["rated_amps"] != "16" || p36Outlet["breaker_id"] != "1" || p36Outlet["switchable"] != "false" || p36Outlet["phase_id"] != "" {
		t.Fatalf("g5 outlet 1: %+v", p36Outlet)
	}
	p36Outlet3, ok := findInfo(p36Inv, "snmp_pdu_outlet_info", "id", "3")
	if !ok || p36Outlet3["receptacle"] != "c13" || p36Outlet3["rated_amps"] != "10" || p36Outlet3["breaker_id"] != "1" {
		t.Fatalf("g5 outlet 3: %+v", p36Outlet3)
	}
	if countMetric(p36Inv, "snmp_pdu_outlet_info") != 36 {
		t.Fatalf("g5 outlet inventory: %d", countMetric(p36Inv, "snmp_pdu_outlet_info"))
	}
	if _, ok := findInfo(p36Inv, "snmp_pdu_outlet_info", "id", "37"); ok {
		t.Fatal("empty g5 outlet slot 37 published")
	}
	p36Tel := normalizeModule(t, e, "panduit_g5", "telemetry", "fixtures/testdata/pdu/panduit-p36e09m/telemetry.raw.prom")
	assertGauge(t, p36Tel, "snmp_pdu_inlet_power_watts", "id", "1", 5918)
	assertGauge(t, p36Tel, "snmp_pdu_phase_voltage_volts", "id", "1", 228.5)
	assertGauge(t, p36Tel, "snmp_pdu_phase_power_watts", "id", "1", 2127)
	assertGauge(t, p36Tel, "snmp_pdu_phase_power_apparent_va", "id", "1", 2145)
	assertGauge(t, p36Tel, "snmp_pdu_phase_power_factor", "id", "1", 0.99)
	assertGauge(t, p36Tel, "snmp_pdu_phase_energy_kwh", "id", "1", 48853.949)
	assertGauge(t, p36Tel, "snmp_pdu_breaker_voltage_volts", "id", "1", 228.4)
	if _, ok := findGauge(p36Tel, "snmp_pdu_breaker_voltage_volts", "id", "7"); ok {
		t.Fatal("empty breaker slot 7 has a voltage series")
	}
	p36State, ok := findInfo(p36Tel, "snmp_pdu_breaker_state_info", "id", "1")
	if !ok || p36State["status"] != "closed" {
		t.Fatalf("g5 breaker 1 state: %+v", p36State)
	}
	if _, ok := findInfo(p36Tel, "snmp_pdu_breaker_state_info", "id", "7"); ok {
		t.Fatal("empty breaker slot 7 published a state")
	}
	if countMetric(p36Tel, "snmp_pdu_outlet_current_amperes") != 0 || countMetric(p36Tel, "snmp_pdu_outlet_power_watts") != 0 || countMetric(p36Tel, "snmp_pdu_outlet_power_apparent_va") != 0 || countMetric(p36Tel, "snmp_pdu_outlet_voltage_volts") != 0 {
		t.Fatal("g5 emitted outlet telemetry")
	}
	statusRaw := []promutil.Series{
		{Name: "pdug5OutletControlStatus", Labels: map[string]string{"pdug5IdentIndex": "1", "pdug5OutletIndex": "1"}, Value: 2},
		{Name: "pdug5OutletControlStatus", Labels: map[string]string{"pdug5IdentIndex": "1", "pdug5OutletIndex": "2"}, Value: 1},
		{Name: "pdug5OutletControlStatus", Labels: map[string]string{"pdug5IdentIndex": "1", "pdug5OutletIndex": "3"}, Value: 4},
		{Name: "pdug5OutletControlStatus", Labels: map[string]string{"pdug5IdentIndex": "1", "pdug5OutletIndex": "37"}, Value: 0},
	}
	statusOut, err := e.Normalize(normalize.Request{VendorID: "panduit_g5", ClientModule: "telemetry", Identity: normalize.ExtractIdentity(statusRaw), Raw: statusRaw})
	if err != nil {
		t.Fatal(err)
	}
	on, ok := findInfo(statusOut, "snmp_pdu_outlet_power_info", "id", "1")
	off, offOK := findInfo(statusOut, "snmp_pdu_outlet_power_info", "id", "2")
	pending, pendingOK := findInfo(statusOut, "snmp_pdu_outlet_power_info", "id", "3")
	if !ok || on["status"] != "on" || !offOK || off["status"] != "off" || !pendingOK || pending["status"] != "pending" {
		t.Fatalf("g5 outlet status: on=%+v off=%+v pending=%+v", on, off, pending)
	}
	if _, ok := findInfo(statusOut, "snmp_pdu_outlet_power_info", "id", "37"); ok {
		t.Fatal("empty g5 outlet slot published a power status")
	}
	lineRaw := []promutil.Series{
		{Name: "pdug5GroupType", Labels: map[string]string{"pdug5IdentIndex": "1", "pdug5GroupIndex": "1"}, Value: 2},
		{Name: "pdug5GroupVoltageMeasType", Labels: map[string]string{"pdug5IdentIndex": "1", "pdug5GroupIndex": "1"}, Value: 5},
		{Name: "pdug5GroupType", Labels: map[string]string{"pdug5IdentIndex": "1", "pdug5GroupIndex": "2"}, Value: 2},
		{Name: "pdug5GroupVoltageMeasType", Labels: map[string]string{"pdug5IdentIndex": "1", "pdug5GroupIndex": "2"}, Value: 6},
		{Name: "pdug5GroupType", Labels: map[string]string{"pdug5IdentIndex": "1", "pdug5GroupIndex": "3"}, Value: 2},
		{Name: "pdug5GroupVoltageMeasType", Labels: map[string]string{"pdug5IdentIndex": "1", "pdug5GroupIndex": "3"}, Value: 7},
		{Name: "pdug5GroupType", Labels: map[string]string{"pdug5IdentIndex": "1", "pdug5GroupIndex": "4"}, Value: 2},
		{Name: "pdug5GroupVoltageMeasType", Labels: map[string]string{"pdug5IdentIndex": "1", "pdug5GroupIndex": "4"}, Value: 2},
	}
	lineOut, err := e.Normalize(normalize.Request{VendorID: "panduit_g5", ClientModule: "inventory", Identity: normalize.ExtractIdentity(lineRaw), Raw: lineRaw})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"1", "2", "3"} {
		b, ok := findInfo(lineOut, "snmp_pdu_breaker_info", "id", id)
		if !ok || b["phase_id"] != "" {
			t.Fatalf("line-to-line breaker %s: %+v", id, b)
		}
	}
	bPhase, ok := findInfo(lineOut, "snmp_pdu_breaker_info", "id", "4")
	if !ok || bPhase["phase_id"] != "1" {
		t.Fatalf("phase-to-neutral breaker: %+v", bPhase)
	}

	vendor, ok = c.VendorForSysObjectID("1.3.6.1.4.1.21239.42.1.53")
	if !ok || vendor != "geist_v5" {
		t.Fatalf("sysObjectID .21239.42.1.53 -> %q ok=%v", vendor, ok)
	}
	geistTel := normalizeModule(t, e, "geist_v5", "telemetry", "fixtures/testdata/pdu/geist-imd3/telemetry.raw.prom")
	assertGauge(t, geistTel, "snmp_pdu_phase_current_amperes", "id", "1", 0.04)
	assertGauge(t, geistTel, "snmp_pdu_phase_voltage_volts", "id", "1", 231.3)
	assertGauge(t, geistTel, "snmp_pdu_inlet_energy_kwh", "id", "1", 172.959)
	assertGauge(t, geistTel, "snmp_pdu_outlet_energy_kwh", "id", "1", 52.176)
	if countMetric(geistTel, "snmp_pdu_breaker_current_amperes") != 0 {
		t.Fatal("geist emitted breaker current")
	}
	if countMetric(geistTel, "snmp_pdu_inlet_current_amperes") != 0 {
		t.Fatal("geist emitted inlet current")
	}
	outletPower, ok := findInfo(geistTel, "snmp_pdu_outlet_power_info", "id", "1")
	if !ok || outletPower["status"] != "on" || outletPower["pdu_id"] != "1" {
		t.Fatalf("outlet 1 power: %+v", outletPower)
	}

	geistInv := normalizeModule(t, e, "geist_v5", "inventory", "fixtures/testdata/pdu/geist-imd3/inventory.raw.prom")
	geistInfo, ok := findInfo(geistInv, "snmp_pdu_system_info", "model", "MUU3EGZ0-06L137-1C14A9A00-S-SALES")
	if !ok || geistInfo["serial_number"] != "DUMMY-SN-0001" || geistInfo["firmware_version"] != "6.3.0" || geistInfo["part_number"] != "UU30007L" || geistInfo["manufacturer"] != "Vertiv" || geistInfo["hostname"] != "DUMMY-HOST-0001" || geistInfo["pdu_id"] != "1" || geistInfo["rated_amps"] != "" || geistInfo["rated_va_min"] != "" || geistInfo["rated_voltage_min"] != "" {
		t.Fatalf("geist system info: %+v", geistInfo)
	}
	geistInlet, ok := findInfo(geistInv, "snmp_pdu_inlet_info", "id", "1")
	if !ok || geistInlet["input_type"] != "wye" || geistInlet["name"] != "Total" {
		t.Fatalf("geist inlet: %+v", geistInlet)
	}
	geistPhase, ok := findInfo(geistInv, "snmp_pdu_phase_info", "id", "1")
	if !ok || geistPhase["name"] != "Phase A" || geistPhase["pdu_id"] != "1" || geistPhase["inlet_id"] != "1" || geistPhase["rated_amps"] != "" {
		t.Fatalf("geist phase: %+v", geistPhase)
	}
	geistOutlet, ok := findInfo(geistInv, "snmp_pdu_outlet_info", "id", "1")
	if !ok || geistOutlet["name"] != "Outlet 1" {
		t.Fatalf("geist outlet: %+v", geistOutlet)
	}
	if countMetric(geistInv, "snmp_pdu_breaker_info") != 0 {
		t.Fatal("geist emitted breaker info")
	}
}

func normalizeModule(t *testing.T, e *normalize.Engine, vendor, module, rawPath string) []promutil.Series {
	t.Helper()
	raw := loadTestdataFixture(t, rawPath)
	out, err := e.Normalize(normalize.Request{
		VendorID:     vendor,
		ClientModule: module,
		Identity:     normalize.ExtractIdentity(raw),
		Raw:          raw,
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func assertGauge(t *testing.T, series []promutil.Series, name, label, value string, want float64) {
	t.Helper()
	got, ok := findGauge(series, name, label, value)
	if !ok || math.Abs(got-want) > 0.0001 {
		t.Fatalf("%s %s=%s: got %v ok=%v want %v", name, label, value, got, ok, want)
	}
}

func assertUniformDigits(t *testing.T, raw []promutil.Series) {
	t.Helper()
	wantTypes := []string{"1", "4", "5", "6", "7", "8", "23"}
	seen := map[string]string{}
	counts := map[string]int{}
	for _, s := range raw {
		if s.Name != "outletSensorDecimalDigits" {
			continue
		}
		typ := s.Labels["sensorType"]
		val := strconv.FormatInt(int64(s.Value), 10)
		counts[typ]++
		if prev, ok := seen[typ]; ok && prev != val {
			t.Fatalf("sensorType %s digits %s and %s", typ, prev, val)
		}
		seen[typ] = val
	}
	for _, typ := range wantTypes {
		if counts[typ] < 2 {
			t.Fatalf("sensorType %s digits rows = %d", typ, counts[typ])
		}
	}
}

// Raritan values are value * 10^-digits, with digits from the *SensorDecimalDigits
// row of the same index. The capture's telemetry walk predates those columns, so
// the test adds the inventory capture's digits rows, then changes some.
func TestRaritanDecimalDigits(t *testing.T) {
	e := normalize.NewEngine(loadCatalog(t))
	tel := loadTestdataFixture(t, "fixtures/testdata/pdu/raritan-px3-5730-v2/telemetry.raw.prom")
	inv := loadTestdataFixture(t, "fixtures/testdata/pdu/raritan-px3-5730-v2/inventory.raw.prom")
	var digits []promutil.Series
	for _, s := range inv {
		if strings.HasSuffix(s.Name, "SensorDecimalDigits") {
			digits = append(digits, s)
		}
	}
	if len(digits) == 0 {
		t.Fatal("inventory capture has no decimal digits rows")
	}
	run := func(edit func(s *promutil.Series)) []promutil.Series {
		t.Helper()
		raw := append([]promutil.Series{}, tel...)
		for _, d := range digits {
			c := promutil.Series{Name: d.Name, Labels: d.Labels, Value: d.Value}
			edit(&c)
			raw = append(raw, c)
		}
		out, err := e.Normalize(normalize.Request{VendorID: "raritan_px", ClientModule: "telemetry", Identity: normalize.ExtractIdentity(raw), Raw: raw})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	// The device's own digits give the same values as the defaults.
	same := run(func(*promutil.Series) {})
	assertGauge(t, same, "snmp_pdu_outlet_current_amperes", "id", "1", 0.317)
	assertGauge(t, same, "snmp_pdu_outlet_power_factor", "id", "1", 0.97)
	assertGauge(t, same, "snmp_pdu_outlet_energy_kwh", "id", "1", 13859.949)
	assertGauge(t, same, "snmp_pdu_inlet_current_amperes", "id", "1", 6.868)
	assertGauge(t, same, "snmp_pdu_inlet_frequency_hertz", "id", "1", 49.9)

	// A unit that reports other precision is scaled by what it reports, per row.
	changed := run(func(s *promutil.Series) {
		switch {
		case s.Name == "outletSensorDecimalDigits" && s.Labels["outletId"] == "1" && s.Labels["sensorType"] == "1":
			s.Value = 2
		case s.Name == "outletSensorDecimalDigits" && s.Labels["outletId"] == "1" && s.Labels["sensorType"] == "4":
			s.Value = 1
		case s.Name == "inletSensorDecimalDigits" && s.Labels["sensorType"] == "23":
			s.Value = 2
		}
	})
	assertGauge(t, changed, "snmp_pdu_outlet_current_amperes", "id", "1", 3.17)
	assertGauge(t, changed, "snmp_pdu_outlet_voltage_volts", "id", "1", 23)
	assertGauge(t, changed, "snmp_pdu_outlet_current_amperes", "id", "2", 0.001*mustGauge(t, tel, "measurementsOutletSensorValue", "2", "1"))
	assertGauge(t, changed, "snmp_pdu_inlet_frequency_hertz", "id", "1", 4.99)

	// Out-of-range digits are not trusted: the series is dropped, not defaulted.
	bogus := run(func(s *promutil.Series) {
		if s.Name == "outletSensorDecimalDigits" && s.Labels["outletId"] == "1" && s.Labels["sensorType"] == "1" {
			s.Value = 12
		}
	})
	if _, ok := findGauge(bogus, "snmp_pdu_outlet_current_amperes", "id", "1"); ok {
		t.Fatal("outlet 1 current published with out-of-range digits")
	}
}

func mustGauge(t *testing.T, raw []promutil.Series, name, outletID, sensorType string) float64 {
	t.Helper()
	for _, s := range raw {
		if s.Name == name && s.Labels["outletId"] == outletID && s.Labels["sensorType"] == sensorType {
			return s.Value
		}
	}
	t.Fatalf("no %s outlet %s type %s", name, outletID, sensorType)
	return 0
}
