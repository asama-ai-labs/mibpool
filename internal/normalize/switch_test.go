// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize_test

import (
	"strings"
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/normalize"
)

func TestDellOS10SwitchNormalization(t *testing.T) {
	c := loadCatalog(t)
	e := normalize.NewEngine(c)
	rawTel := loadTestdataFixture(t, "fixtures/testdata/switch/dell-os10-s4148t-on/telemetry.raw.prom")
	rawInv := loadTestdataFixture(t, "fixtures/testdata/switch/dell-os10-s4148t-on/inventory.raw.prom")

	tel, err := e.Normalize(normalize.Request{
		VendorID:     "dell_os10",
		ClientModule: "telemetry",
		Identity:     normalize.ExtractIdentity(rawTel),
		Raw:          rawTel,
	})
	if err != nil {
		t.Fatal(err)
	}
	if countMetric(tel, "snmp_switch_if_oper_status") < 1 {
		t.Fatal("missing snmp_switch_if_oper_status")
	}
	if countMetric(tel, "snmp_switch_if_admin_status") < 1 {
		t.Fatal("missing snmp_switch_if_admin_status")
	}
	st, ok := findInfo(tel, "snmp_switch_if_oper_status", "if_index", "10")
	if !ok || st["status"] != "up" {
		t.Fatalf("ifIndex 10 oper status: %+v", st)
	}
	st, ok = findInfo(tel, "snmp_switch_if_oper_status", "if_index", "24")
	if !ok || st["status"] != "down" {
		t.Fatalf("ifIndex 24 oper status: %+v", st)
	}
	if countMetric(tel, "snmp_switch_psu_health_info") < 1 {
		t.Fatal("missing snmp_switch_psu_health_info")
	}
	psu, ok := findInfo(tel, "snmp_switch_psu_health_info", "id", "1")
	if !ok || psu["health"] != "OK" {
		t.Fatalf("PSU health: %+v", psu)
	}
	if !hasMetric(tel, "snmp_switch_if_in_octets") {
		t.Fatal("missing snmp_switch_if_in_octets")
	}
	if countMetric(tel, "snmp_switch_cpu_load") < 1 {
		t.Fatal("missing snmp_switch_cpu_load")
	}
	if countMetric(tel, "snmp_switch_if_fcs_errors") < 1 {
		t.Fatal("missing snmp_switch_if_fcs_errors")
	}
	if countMetric(tel, "snmp_switch_storage_used_bytes") < 1 {
		t.Fatal("missing snmp_switch_storage_used_bytes")
	}
	if hasMetric(tel, "snmp_switch_storage_info") || hasMetric(tel, "snmp_switch_storage_size_bytes") {
		t.Fatal("storage info/size should be inventory-only")
	}

	inv, err := e.Normalize(normalize.Request{
		VendorID:     "dell_os10",
		ClientModule: "inventory",
		Identity:     normalize.ExtractIdentity(rawInv),
		Raw:          rawInv,
	})
	if err != nil {
		t.Fatal(err)
	}
	if countMetric(inv, "snmp_switch_processor_info") < 1 {
		t.Fatal("missing snmp_switch_processor_info")
	}
	proc, ok := findInfo(inv, "snmp_switch_processor_info", "id", "196608")
	if !ok || !strings.Contains(proc["name"], "Atom") || proc["type"] != "processor" {
		t.Fatalf("processor info: %+v", proc)
	}
	if countMetric(inv, "snmp_switch_memory_info") != 1 {
		t.Fatalf("want 1 physical memory row, got %d", countMetric(inv, "snmp_switch_memory_info"))
	}
	mem, ok := findInfo(inv, "snmp_switch_memory_info", "id", "1")
	if !ok || mem["name"] != "Physical memory" || mem["type"] != "ram" || mem["size_bytes"] == "" {
		t.Fatalf("memory info: %+v", mem)
	}
	if countMetric(inv, "snmp_switch_storage_info") < 1 {
		t.Fatal("missing snmp_switch_storage_info")
	}
	stRow, ok := findInfo(inv, "snmp_switch_storage_info", "id", "1")
	if !ok || stRow["name"] != "Physical memory" || stRow["type"] != "ram" || stRow["size_bytes"] == "" {
		t.Fatalf("storage info: %+v", stRow)
	}
	if hasMetric(inv, "snmp_switch_storage_size_bytes") {
		t.Fatal("storage_size_bytes should be merged into storage_info")
	}
	disk, ok := findInfo(inv, "snmp_switch_disk_info", "id", "393232")
	if !ok || !strings.Contains(disk["name"], "SCSI disk") || disk["size_bytes"] == "" {
		t.Fatalf("disk info: %+v", disk)
	}
	diskStor, ok := findInfo(inv, "snmp_switch_storage_info", "id", "393232")
	if !ok || diskStor["name"] != disk["name"] || diskStor["size_bytes"] != disk["size_bytes"] || diskStor["type"] != "diskStorage" {
		t.Fatalf("disk should also appear in storage_info: %+v", diskStor)
	}
	if countMetric(inv, "snmp_switch_lag_info") < 1 {
		t.Fatal("missing snmp_switch_lag_info")
	}
	lag, ok := findInfo(inv, "snmp_switch_lag_info", "if_index", "16")
	if !ok || lag["lag_if_index"] != "174" || lag["actor_oper_key"] != "1" {
		t.Fatalf("lag member ethernet1/1/1: %+v", lag)
	}
	if hasMetric(inv, "snmp_switch_lag_member_info") || hasMetric(inv, "snmp_switch_lag_member_attached_agg_id") {
		t.Fatal("lag member metrics should be merged into lag_info")
	}
	for _, s := range inv {
		if s.Name != "snmp_switch_lag_info" {
			continue
		}
		if s.Labels["actor_oper_key"] == "" || s.Labels["actor_oper_key"] == "0" {
			t.Fatalf("lag_info emitted without lag: %+v", s.Labels)
		}
		if s.Labels["lag_if_index"] == "" {
			t.Fatalf("lag_info missing lag_if_index: %+v", s.Labels)
		}
	}
	sys, ok := findInfo(inv, "snmp_switch_system_info", "", "")
	if !ok || sys["manufacturer"] != "Dell" {
		t.Fatalf("system info: %+v", sys)
	}
	if sys["firmware_version"] != "10.5.4.4" || sys["model"] != "S4148T-ON" {
		t.Fatalf("system firmware/model: %+v", sys)
	}
	if sys["hostname"] != "DUMMY-HOST-0011" || sys["location"] == "" {
		t.Fatalf("system hostname/location: %+v", sys)
	}
	if _, ok := sys["sys_descr"]; ok {
		t.Fatalf("sys_descr should be parsed away: %+v", sys)
	}
	if countMetric(inv, "snmp_switch_ethernet_info") < 1 {
		t.Fatal("missing snmp_switch_ethernet_info")
	}
	if countMetric(inv, "snmp_switch_portchannel_info") < 1 {
		t.Fatal("missing snmp_switch_portchannel_info")
	}
	if countMetric(inv, "snmp_switch_vlan_info") < 1 {
		t.Fatal("missing snmp_switch_vlan_info")
	}
	if hasMetric(inv, "snmp_switch_if_info") {
		t.Fatal("snmp_switch_if_info should be split by ifType")
	}
	if hasMetric(inv, "snmp_switch_fru_info") {
		t.Fatal("snmp_switch_fru_info should be split into typed hardware metrics")
	}
	ch, ok := findInfo(inv, "snmp_switch_chassis_info", "id", "1")
	if !ok || ch["model"] != "S4148T-ON" || ch["mac_address"] == "" {
		t.Fatalf("chassis info: %+v", ch)
	}
	if ch["hw_rev"] != "A02" || ch["firmware_version"] != "10.5.4.4" || ch["ppid"] == "" {
		t.Fatalf("chassis hw/fw/ppid: %+v", ch)
	}
	card, ok := findInfo(inv, "snmp_switch_card_info", "id", "1")
	if !ok || card["chassis_id"] != "1" || card["hw_rev"] != "A02" || card["type"] != "s4148Ton" {
		t.Fatalf("card info: %+v", card)
	}
	if countMetric(inv, "snmp_switch_fan_tray_info") < 1 {
		t.Fatal("missing snmp_switch_fan_tray_info")
	}
	tray, ok := findInfo(inv, "snmp_switch_fan_tray_info", "id", "1")
	if !ok || tray["hw_rev"] != "A00" {
		t.Fatalf("fan tray hw_rev: %+v", tray)
	}
	if countMetric(inv, "snmp_switch_fan_info") < 1 {
		t.Fatal("missing snmp_switch_fan_info")
	}
	psuInv, ok := findInfo(inv, "snmp_switch_psu_info", "id", "1")
	if !ok || psuInv["name"] != "Power Supply Module 1" || psuInv["serial_number"] == "" || psuInv["ppid"] == "" {
		t.Fatalf("PSU info: %+v", psuInv)
	}
	if psuInv["type"] != "ac" || psuInv["hw_rev"] != "A00" {
		t.Fatalf("PSU type/hw_rev: %+v", psuInv)
	}
	if countMetric(inv, "snmp_switch_transceiver_info") != 2 {
		t.Fatalf("want 2 transceivers (Mellanox+FINISAR), got %d", countMetric(inv, "snmp_switch_transceiver_info"))
	}
	mlx, ok := findInfo(inv, "snmp_switch_transceiver_info", "name", "ethernet1/1/25")
	if !ok || mlx["manufacturer"] != "Mellanox" || mlx["capacity"] != "40GIGE" {
		t.Fatalf("Mellanox transceiver: %+v", mlx)
	}
	fin, ok := findInfo(inv, "snmp_switch_transceiver_info", "name", "ethernet1/1/26")
	if !ok || fin["manufacturer"] != "FINISAR CORP" {
		t.Fatalf("FINISAR transceiver: %+v", fin)
	}
	if countMetric(inv, "snmp_switch_lldp_neighbor_info") < 1 {
		t.Fatal("missing snmp_switch_lldp_neighbor_info")
	}
	if hasMetric(inv, "snmp_switch_lldp_local_port_info") {
		t.Fatal("snmp_switch_lldp_local_port_info should be removed")
	}
	lldp, ok := findInfo(inv, "snmp_switch_lldp_neighbor_info", "local_port", "1376")
	if !ok || lldp["local_port_id"] != "ethernet1/1/26" {
		t.Fatalf("lldp neighbor local_port_id: %+v", lldp)
	}
	if countMetric(inv, "snmp_switch_fdb_entry_info") < 1 {
		t.Fatal("missing snmp_switch_fdb_entry_info")
	}
	iface, ok := findInfo(inv, "snmp_switch_ethernet_info", "if_index", "17")
	if !ok || iface["mac_address"] != "02:00:00:00:00:31" {
		t.Fatalf("ifIndex 17 mac: %+v", iface)
	}
	if iface["speed_mbps"] == "" {
		t.Fatalf("ifIndex 17 missing speed_mbps: %+v", iface)
	}
	if iface["capacity"] != "10GIGE" {
		t.Fatalf("ifIndex 17 capacity: %+v", iface)
	}
	if iface["card_id"] != "1" {
		t.Fatalf("ifIndex 17 card_id: %+v", iface)
	}
	if _, ok := iface["type"]; ok {
		t.Fatalf("type should be implied by metric name: %+v", iface)
	}
	po, ok := findInfo(inv, "snmp_switch_portchannel_info", "if_index", "174")
	if !ok || po["name"] != "port-channel1" {
		t.Fatalf("port-channel1: %+v", po)
	}
	vlan, ok := findInfo(inv, "snmp_switch_vlan_info", "if_index", "115")
	if !ok || vlan["name"] != "vlan3398" {
		t.Fatalf("vlan3398: %+v", vlan)
	}
	if hasMetric(inv, "snmp_switch_if_speed_mbps") {
		t.Fatal("snmp_switch_if_speed_mbps should be merged into ethernet/portchannel info")
	}
}

func TestVendorForSysObjectIDIncludesSwitch(t *testing.T) {
	c := loadCatalog(t)
	vendor, ok := c.VendorForSysObjectID("1.3.6.1.4.1.674.11000.5000.100.2.1.8")
	if !ok || vendor != "dell_os10" {
		t.Fatalf("got (%q, %v), want dell_os10", vendor, ok)
	}
	if c.VendorClass["dell_os10"] != "switch" {
		t.Fatalf("dell_os10 class: %q", c.VendorClass["dell_os10"])
	}
	if c.VendorClass["dell"] != "server" {
		t.Fatalf("dell class: %q", c.VendorClass["dell"])
	}
}
