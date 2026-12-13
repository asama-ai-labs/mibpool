// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize

import (
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

func TestRenderTemplate(t *testing.T) {
	a := map[string]string{"x": "1", "y": ""}
	b := map[string]string{"y": "2", "z": "3"}
	cases := []struct {
		tmpl string
		want string
		ok   bool
	}{
		{"{x}.{y}", "1.2", true}, // y falls through to the second map
		{"pre-{z}", "pre-3", true},
		{"plain", "plain", true},
		{"{x}.{missing}", "", false},
		{"open {x", "open {x", true},
	}
	for _, c := range cases {
		got, ok := renderTemplate(c.tmpl, a, b)
		if got != c.want || ok != c.ok {
			t.Errorf("renderTemplate(%q) = %q, %v; want %q, %v", c.tmpl, got, ok, c.want, c.ok)
		}
	}
}

func TestApplyExtract(t *testing.T) {
	rules := []Extract{
		{Label: "firmware_version", From: "sys_descr", Regex: `JUNOS ([^\s,\]]+)`},
		{Label: "model", From: "sys_descr", Regex: `Juniper Networks, Inc\. (\S+)`},
		{Label: "model", From: "box_descr", Regex: `^Juniper ([A-Za-z]+[0-9][^\s]*)`},
	}

	l := map[string]string{
		"sys_descr": "Juniper Networks, Inc. qfx5100-48s-6q Ethernet Switch, kernel JUNOS 14.1X53-D40.8, Build date",
		"box_descr": "Juniper QFX5100-48S-6Q Switch",
	}
	applyExtract(l, rules)
	if l["firmware_version"] != "14.1X53-D40.8" || l["model"] != "qfx5100-48s-6q" {
		t.Fatalf("from sysDescr: %v", l)
	}

	// Anonymized sysDescr: model falls back to jnxBoxDescr.
	l = map[string]string{"sys_descr": "host.example.org", "box_descr": "Juniper EX4600-40F Switch"}
	applyExtract(l, rules)
	if l["model"] != "EX4600-40F" {
		t.Fatalf("box_descr fallback: %v", l)
	}

	// A virtual chassis has no model-shaped token.
	l = map[string]string{"sys_descr": "host.example.org", "box_descr": "Juniper Virtual Chassis Switch"}
	applyExtract(l, rules)
	if _, ok := l["model"]; ok {
		t.Fatalf("virtual chassis must leave model unset: %v", l)
	}

	// An existing value is never overwritten.
	l = map[string]string{"model": "set", "box_descr": "Juniper MX960"}
	applyExtract(l, rules)
	if l["model"] != "set" {
		t.Fatalf("overwrote model: %v", l)
	}
}

func TestTrimNULLabels(t *testing.T) {
	raw := []promutil.Series{
		{Name: "a", Labels: map[string]string{"name": "B3\x00", "id": "1"}},
		{Name: "b", Labels: map[string]string{"name": "clean"}},
	}
	got := trimNULLabels(raw)
	if got[0].Labels["name"] != "B3" || got[0].Labels["id"] != "1" || got[1].Labels["name"] != "clean" {
		t.Fatalf("trimmed: %+v", got)
	}
	if raw[0].Labels["name"] != "B3\x00" {
		t.Fatal("input was modified")
	}
	clean := raw[1:]
	if out := trimNULLabels(clean); &out[0] != &clean[0] {
		t.Fatal("clean input should be returned as is")
	}
}

func TestDecodeOctets(t *testing.T) {
	cases := []struct {
		value, typ string
		want       string
		ok         bool
	}{
		{"0x001122334455", "macAddress", "00:11:22:33:44:55", true},
		{"0xAABBCCDDEEFF", "macAddress", "AA:BB:CC:DD:EE:FF", true},
		{"0x0011223344", "macAddress", "", false},            // not 6 bytes
		{"0x010A000001", "networkAddress", "10.0.0.1", true}, // IPv4
		{"0x02FE800000000000000000000000000001", "networkAddress", "fe80::1", true},
		{"0x010A0000", "networkAddress", "", false},   // truncated IPv4
		{"0x030A000001", "networkAddress", "", false}, // unknown family
		{"0x4574682D31", "interfaceName", "Eth-1", true},
		{"0x45746800", "local", "Eth", true},           // trailing NUL trimmed
		{"0x00FF", "interfaceName", "", false},         // not printable
		{"Gi1/0/1", "interfaceName", "", false},        // already text
		{"AA:BB:CC:DD:EE:FF", "macAddress", "", false}, // already a MAC
		{"0x4574682D31", "", "", false},                // no subtype collected
		{"0xZZ", "interfaceName", "", false},           // invalid hex
	}
	for _, c := range cases {
		got, ok := decodeOctets(c.value, c.typ)
		if ok != c.ok || got != c.want {
			t.Errorf("decodeOctets(%q, %q) = %q, %v; want %q, %v", c.value, c.typ, got, ok, c.want, c.ok)
		}
	}
}
