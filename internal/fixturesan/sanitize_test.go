// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package fixturesan

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every identifier below is made up; none comes from a real device.

func run(t *testing.T, files map[string]string) map[string]string {
	t.Helper()
	s := New(NewState())
	for name, body := range files {
		s.Collect(FormatOf(name), []byte(body))
	}
	out := map[string]string{}
	for name, body := range files {
		b, _ := s.Rewrite(FormatOf(name), []byte(body))
		out[name] = string(b)
	}
	return out
}

func sanitizeOne(t *testing.T, body string) string {
	t.Helper()
	return run(t, map[string]string{"x.prom": body})["x.prom"]
}

func mustContain(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
}

func mustNotContain(t *testing.T, got string, bad ...string) {
	t.Helper()
	for _, b := range bad {
		if strings.Contains(strings.ToUpper(got), strings.ToUpper(b)) {
			t.Errorf("still contains %q:\n%s", b, got)
		}
	}
}

func TestKeyRulesKeepShapeAndDistinctness(t *testing.T) {
	got := sanitizeOne(t, strings.Join([]string{
		`m{systemServiceTag="ABC1234"} 1`,
		`m{chassisServiceTagName="ABC1234"} 1`,
		`m{memoryDeviceSerialNumberName="11AA22BB"} 1`,
		`m{memoryDeviceSerialNumberName="11AA22CC"} 1`,
		`m{ifPhysAddress="AA:BB:CC:01:02:03"} 1`,
		`m{dot1qTpFdbAddress="aa:bb:cc:01:02:03"} 1`,
		`m{controllerSASAddress="0x5ABCDEF012345678"} 1`,
		`m{machineLevelUUID="1234567890ABCDEF1234567890ABCDEF"} 1`,
		`m{lldpRemChassisId="12345678-9abc-def0-1234-56789abcdef0"} 1`,
		`lldpRemChassisIdSubtype_info{lldpRemChassisIdSubtype="macAddress"} 1`,
		`m{os10CardExpServiceCode="111 222 333 44"} 1`,
		`m{CntlrLicenseKey="XXXXX-XXXXX-XXXXX-XXXXX-AB12C"} 1`,
		`m{sysName="rack1-sw-01"} 1`,
		`m{ifAlias="uplink to core-7"} 1`,
		`m{ifAlias="ethernet1/1/3"} 1`,
		`m{physicalDiskPartNumber="CN-0ABC12-AB123-1AB-0A1B-A00"} 1`,
		"",
	}, "\n"))
	mustNotContain(t, got, "ABC1234", "11AA22BB", "11AA22CC", "AA:BB:CC", "5ABCDEF0", "1234567890AB",
		"12345678-9abc", "111 222", "AB12C", "rack1-sw", "core-7", "0ABC12-AB123")
	mustContain(t, got,
		`systemServiceTag="DUMMY-TAG-0001"`, `chassisServiceTagName="DUMMY-TAG-0001"`,
		`"DUMMY-SN-0001"`, `"DUMMY-SN-0002"`,
		`ifPhysAddress="02:00:00:00:00:01"`, `dot1qTpFdbAddress="02:00:00:00:00:01"`,
		`controllerSASAddress="0x5000DDDD00000001"`,
		`machineLevelUUID="00000000000040008000000000000001"`,
		`lldpRemChassisId="00000000-0000-4000-8000-000000000002"`,
		// An LLDP subtype names an encoding, not an identifier: it stays.
		`lldpRemChassisIdSubtype="macAddress"`,
		`ifAlias="ethernet1/1/3"`, `"DUMMY-PPID-0001"`)
}

func TestIdentifierFoundInsideOtherValues(t *testing.T) {
	got := run(t, map[string]string{
		"a/inventory.raw.prom": strings.Join([]string{
			`m{cpqSiSysSerialNum="ZZ9Q8W7E6R"} 1`,
			`m{CntlrBoardSerialNumber="iLOZZ9Q8W7E6R"} 1`,
			`m{cpqDaCntlrSerialNumber="QQ1234ABCDXYZ "} 1`,
			`m{cpqDaLogDrvOsName="00FAEA73QQ1234ABCDXYZ 2B14"} 1`,
			// "P1 ZZ9Q8W7E6R" in hex
			`m{CntlrHostGUID="0x5031205A5A3951385737453652"} 1`,
			`m{pCIDeviceDescriptionName="0x5A5A3951385737453652"} 1`,
			`m{networkDeviceProductName="Intel NIC - AA:BB:CC:0A:0B:0C"} 1`,
			`m{networkDeviceCurrentMACAddress="AA:BB:CC:0A:0B:0C"} 1`,
			`m{racURL="https://10.20.30.40:443"} 1`,
			`m{systemFQDN="node7.lab.corp.example-site.com"} 1`,
			`m{eventLogRecord="login from node7 at 10.20.30.40"} 1`,
			"",
		}, "\n"),
		"a/inventory.prom": `snmp_server_system_info{serial_number="ZZ9Q8W7E6R",hostname="node7.lab.corp.example-site.com"} 1` + "\n",
	})
	raw, canon := got["a/inventory.raw.prom"], got["a/inventory.prom"]
	mustNotContain(t, raw+canon, "ZZ9Q8W7E6R", "QQ1234ABCDXYZ", "5A5A3951385737453652", "AA:BB:CC", "10.20.30.40", "example-site", "node7")
	mustContain(t, raw, `cpqDaCntlrSerialNumber="DUMMY-SN-0003 "`, `cpqDaLogDrvOsName="00FAEA73DUMMY-SN-0003 2B14"`,
		`racURL="https://192.0.2.1:443"`, "Intel NIC - 02:00:00:00:00:01")
	mustContain(t, canon, `serial_number="DUMMY-SN-0001"`)
}

func TestLeavesNonIdentifiersAlone(t *testing.T) {
	in := strings.Join([]string{
		`# HELP m Firmware 2.85.85.85 on 10.0.0.1-like versions.`,
		`m{racFirmwareVersion="2.85.85.85",sysObjectID="1.3.6.1.4.1.674.11000.5000.100.2.1.8"} 1`,
		`m{sysDescr="OS Version: 10.5.4.4. System Type: S4148T-ON"} 1`,
		`m{enclosureServiceTag="Not Applicable",chassisAssetTagName="",cpqSeCPUSerialNumber="0x0000000000000000"} 1`,
		`m{fqdd="Disk.Bay.0:Enclosure.Internal.0-1:RAID.Integrated.1-1",slot="DIMM.Socket.A1"} 1`,
		`m{pCIDeviceDescriptionName="0x496E74656C20436F72706F726174696F6E"} 1`,
		`m{lldpRemPortDesc="Embedded ALOM, Port 1",lldpRemPortId="ethernet1/1/25"} 1`,
		`m{sysContact="Contact Support"} 1`,
		`m 42`,
		"",
	}, "\n")
	if got := sanitizeOne(t, in); got != in {
		t.Fatalf("changed:\n%s", got)
	}
}

func TestCIMTimeToUTC(t *testing.T) {
	got := sanitizeOne(t, `m{eventLogDateName="20231125235930.000000-360"} 1`+"\n")
	mustContain(t, got, `"20231126055930.000000+000"`)
	if again := sanitizeOne(t, got); again != got {
		t.Fatalf("not idempotent: %s", again)
	}
}

func TestIdempotentAndConsistentAcrossRuns(t *testing.T) {
	in := `m{serial_number="ZZ9Q8W7E6R",mac_address="AA:BB:CC:0A:0B:0C",hostname="h1.site.example-site.com"} 1` + "\n"
	st := NewState()
	s := New(st)
	s.Collect(FormatProm, []byte(in))
	first, _ := s.Rewrite(FormatProm, []byte(in))

	s2 := New(st) // same saved state, fresh sanitizer
	s2.Collect(FormatProm, first)
	second, keys := s2.Rewrite(FormatProm, first)
	if string(second) != string(first) || len(keys) != 0 {
		t.Fatalf("second run changed %v:\n%s", keys, second)
	}
	// A later file with the same serial gets the same placeholder.
	later, _ := s2.Rewrite(FormatProm, []byte(`n{CntlrSerialNumber="ZZ9Q8W7E6R"} 1`+"\n"))
	mustContain(t, string(later), `"DUMMY-SN-0001"`)
}

func TestWalkFormat(t *testing.T) {
	got := run(t, map[string]string{
		"a.prom": `m{productSerialNumber="ZQ12345678"} 1` + "\n",
		"walks/w.txt": strings.Join([]string{
			"# header",
			"--- walking 1.3.6.1.4.1.21239 ---",
			"  .5.2.1.4.0 = ZQ12345678",
			`.1.3.6.1.2.1.2.2.1.6.1 = Hex-STRING: AA BB CC 0A 0B 0C `,
			`.1.3.6.1.2.1.4.20.1.1.10 = IpAddress: 10.9.8.7`,
			`.1.3.6.1.2.1.1.5.0 = STRING: "plain"`,
			"",
		}, "\n"),
	})["walks/w.txt"]
	mustNotContain(t, got, "ZQ12345678", "AA BB CC", "10.9.8.7")
	mustContain(t, got, "  .5.2.1.4.0 = DUMMY-SN-0001", "Hex-STRING: 02 00 00 00 00 01 ", "IpAddress: 192.0.2.1", `STRING: "plain"`)
}

func TestSnmprecFormat(t *testing.T) {
	hx := func(s string) string { return hex.EncodeToString([]byte(s)) }
	got := run(t, map[string]string{
		"a.prom": `m{productSerialNumber="ZQ12345678"} 1` + "\n",
		"rec/r.snmprec": strings.Join([]string{
			"# header",
			"1.3.6.1.4.1.21239.5.2.1.4.0|4|ZQ12345678",
			"1.3.6.1.4.1.21239.5.2.1.5.0|4x|" + hx("ZQ12345678"),
			"1.3.6.1.2.1.2.2.1.6.1|4x|aabbcc0a0b0c",
			"1.3.6.1.2.1.2.2.1.6.2|4x|AABBCC0A0B0C",
			"1.3.6.1.2.1.4.20.1.1.10|64|10.9.8.7",
			"1.3.6.1.2.1.4.20.1.1.11|64x|0a090807",
			"1.3.6.1.2.1.1.5.0|4|plain",
			"1.3.6.1.2.1.1.3.0|67|123456",
			"1.3.6.1.2.1.1.6.0|4:numeric|ZQ12345678",
			"",
		}, "\n"),
	})["rec/r.snmprec"]
	mustNotContain(t, got, "|4|ZQ12345678", hx("ZQ12345678"), "aabbcc", "AABBCC", "|10.9.8.7\n1.3.6.1.2.1.4.20.1.1.11", "0a090807")
	mustContain(t, got,
		"1.3.6.1.4.1.21239.5.2.1.4.0|4|DUMMY-SN-0001\n",
		"1.3.6.1.4.1.21239.5.2.1.5.0|4x|"+hx("DUMMY-SN-0001")+"\n",
		"1.3.6.1.2.1.2.2.1.6.1|4x|020000000001\n",
		"1.3.6.1.2.1.2.2.1.6.2|4x|020000000001\n",
		"1.3.6.1.2.1.4.20.1.1.10|64|192.0.2.1\n",
		"1.3.6.1.2.1.4.20.1.1.11|64x|c0000201\n",
		"1.3.6.1.2.1.1.5.0|4|plain\n",
		"1.3.6.1.2.1.1.3.0|67|123456\n",
		"1.3.6.1.2.1.1.6.0|4:numeric|ZQ12345678\n",
	)

	// The release check refuses what the sanitizer could not read.
	findings := (&Checker{}).CheckFile("r.snmprec", FormatSnmprec, []byte(got))
	var parse []int
	for _, f := range findings {
		if f.Check == "S-PARSE" {
			parse = append(parse, f.Line)
		}
	}
	if len(parse) != 1 || parse[0] != 10 {
		t.Fatalf("want one S-PARSE on the variation-module line 10, got %v", findings)
	}
}

func TestLabelEscapesRoundTrip(t *testing.T) {
	in := `m{sysDescr="a \"quoted\" \\n text",serial_number="ZZ9Q8W7E6R"} 1` + "\n"
	got := sanitizeOne(t, in)
	mustContain(t, got, `sysDescr="a \"quoted\" \\n text"`, `serial_number="DUMMY-SN-0001"`)
}

func TestStateRefusesGitWorkTree(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadState(filepath.Join(dir, "state")); err == nil {
		t.Fatal("state inside a git work tree was accepted")
	}
	st, err := LoadState(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st.placeholder(ClassSerial, "ZZ9Q8W7E6R")
	if err := st.Save(); err != nil {
		t.Fatal(err)
	}
	again, err := LoadState(st.dir)
	if err != nil || again.Len() != 1 {
		t.Fatalf("reload: %v, %d values", err, again.Len())
	}
}

func TestChecker(t *testing.T) {
	dirty := strings.Join([]string{
		`m{serial_number="ZZ9Q8W7E6R"} 1`,
		`m{eventLogDateName="20231125235930.000000-360"} 1`,
		`m{x="0x5A5A3951385737453652"} 1`,
		`m{broken="unterminated} 1`,
		`m{note="lab at acme-internal"} 1`,
		"",
	}, "\n")
	st := NewState()
	st.placeholder(ClassSerial, "ZZ9Q8W7E6R")
	c := &Checker{Known: New(st), Deny: []string{"ACME-INTERNAL"}}
	checks := map[string]bool{}
	for _, f := range c.CheckFile("x.prom", FormatProm, []byte(dirty)) {
		checks[f.Check] = true
		if strings.Contains(f.String(), "ZZ9Q8W7E6R") || strings.Contains(f.String(), "acme") {
			t.Errorf("finding prints the value: %s", f)
		}
	}
	for _, want := range []string{"S-RESAN", "S-KNOWN", "S-TZ", "S-HEX", "S-PARSE", "S-DENY"} {
		if !checks[want] {
			t.Errorf("no %s finding (got %v)", want, checks)
		}
	}

	clean := sanitizeOne(t, `m{serial_number="ZZ9Q8W7E6R",mac_address="AA:BB:CC:0A:0B:0C"} 1`+"\n")
	if f := (&Checker{Known: New(st)}).CheckFile("x.prom", FormatProm, []byte(clean)); len(f) != 0 {
		t.Fatalf("clean file has findings: %v", f)
	}
}

func TestFalsePositivesSeenInRealFixtures(t *testing.T) {
	got := run(t, map[string]string{
		"switch.raw.prom": strings.Join([]string{
			`m{ifAlias="Provisioning"} 1`,
			`m{ifAlias="QQ7W8E9R0T"} 1`,
			"",
		}, "\n"),
		"server.raw.prom": strings.Join([]string{
			`m{cpqHoFwVerDisplayName="Intelligent Provisioning"} 1`,
			`m{cpqSiSysSerialNum="QQ7W8E9R0T"} 1`,
			"",
		}, "\n"),
		"walks/pdu.txt": strings.Join([]string{
			"  .3.2.3.1.6.1.1.1 = 3.3.10.5-43736",
			"  .3.2.3.1.6.1.1.2 = 3.3.10.5",
			"  .10.1.1.2.1.14.1 = 00-00-00-00-00-01",
			"  .6.3.2.2.1.11.1 = 0x000000000001",
			"",
		}, "\n"),
	})
	mustContain(t, got["server.raw.prom"], `"Intelligent Provisioning"`)
	mustContain(t, got["switch.raw.prom"], `ifAlias="DUMMY-ALIAS-0001"`)
	// One real value, one placeholder, whatever label it was found under.
	alias := strings.Split(strings.Split(got["switch.raw.prom"], "\n")[1], `"`)[1]
	if !strings.Contains(got["server.raw.prom"], `cpqSiSysSerialNum="`+alias+`"`) {
		t.Errorf("serial and alias got different placeholders:\n%s\n%s", got["switch.raw.prom"], got["server.raw.prom"])
	}
	mustContain(t, got["walks/pdu.txt"], "= 3.3.10.5-43736", "= 3.3.10.5\n", "= 00-00-00-00-00-01", "= 0x000000000001")
}

func TestTextReplacesOnlySavedIdentifiers(t *testing.T) {
	st := NewState()
	s := New(st)
	s.Collect(FormatProm, []byte(`m{systemServiceTag="ABC1234",ifPhysAddress="AA:BB:CC:01:02:03"} 1`+"\n"))
	doc := "| Service tag | `ABC1234` |\nMAC aa-bb-cc-01-02-03, other 11:22:33:44:55:66, at 10.9.8.7\n"
	got, _ := s.Rewrite(FormatText, []byte(doc))
	want := "| Service tag | `DUMMY-TAG-0001` |\nMAC 02-00-00-00-00-01, other 11:22:33:44:55:66, at 10.9.8.7\n"
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestSerialEqualToMACKeepsItsOwnShape(t *testing.T) {
	got := sanitizeOne(t, `m{serial_number="AABBCC0A0B0C",mac_address="AA:BB:CC:0A:0B:0C"} 1`+"\n")
	mustContain(t, got, `serial_number="DUMMY-SN-0001"`, `mac_address="02:00:00:00:00:01"`)
}
