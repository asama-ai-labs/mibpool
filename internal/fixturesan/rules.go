// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package fixturesan

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Class is the kind of identifier a placeholder stands for.
type Class string

const (
	ClassSerial     Class = "SN"
	ClassTag        Class = "TAG"   // Dell service tag, node ID
	ClassPPID       Class = "PPID"  // Dell piece part ID
	ClassESC        Class = "ESC"   // Dell express service code
	ClassAsset      Class = "ASSET" // asset tag
	ClassLicense    Class = "LIC"
	ClassUUID       Class = "UUID"
	ClassMAC        Class = "MAC"
	ClassWWN        Class = "WWN" // SAS address, WWN
	ClassHost       Class = "HOST"
	ClassDomain     Class = "DOMAIN"
	ClassIP         Class = "IP"
	ClassEmail      Class = "EMAIL"
	ClassAlias      Class = "ALIAS"    // ifAlias: free text an operator typed
	ClassPortDesc   Class = "PORTDESC" // LLDP neighbour port description
	ClassLocation   Class = "LOC"
	ClassContact    Class = "CONTACT"
	ClassChassisID  Class = "CHASSIS" // LLDP neighbour chassis ID that is neither MAC nor UUID
	placeholderWord       = "DUMMY"
)

// render is the canonical placeholder for the n-th value of class.
func render(class Class, n int) string {
	switch class {
	case ClassMAC:
		return fmt.Sprintf("02:00:00:00:%02X:%02X", (n>>8)&0xff, n&0xff)
	case ClassWWN:
		return fmt.Sprintf("0x5000DDDD%08X", n)
	case ClassUUID:
		return fmt.Sprintf("00000000-0000-4000-8000-%012X", n)
	case ClassIP:
		nets := []string{"192.0.2.", "198.51.100.", "203.0.113."}
		i := (n - 1) / 254
		return nets[i%len(nets)] + strconv.Itoa((n-1)%254+1)
	case ClassEmail:
		return fmt.Sprintf("dummy%04d@example.invalid", n)
	case ClassDomain:
		return fmt.Sprintf("dummy%04d.example.invalid", n)
	}
	return fmt.Sprintf("%s-%s-%04d", placeholderWord, class, n)
}

// hexClass reports classes whose core is a run of hex digits.
func hexClass(c Class) bool { return c == ClassMAC || c == ClassUUID || c == ClassWWN }

// keyClass maps a label name and its value to the class every value of that
// label belongs to. It returns "" when the label is not an identifier.
func keyClass(key, value string) Class {
	k := strings.ToLower(key)
	has := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(k, s) {
				return true
			}
		}
		return false
	}
	switch {
	case (has("remchassisid") && !has("subtype")) || k == "remote_chassis_id":
		switch {
		case isMAC(value):
			return ClassMAC
		case isUUID(value):
			return ClassUUID
		}
		return ClassChassisID
	case has("remportid") || k == "remote_port_id":
		if isMAC(value) {
			return ClassMAC
		}
		return ""
	case has("macaddr", "physaddress", "fdbaddress") || k == "mac_address" || k == "mac" || k == "hex-string":
		if isMAC(value) {
			return ClassMAC
		}
		return ""
	case has("sasaddress", "wwn", "wwpn"):
		if hexDigits(value) == 16 {
			return ClassWWN
		}
		return ClassSerial
	case has("uuid", "guid"):
		if isUUID(value) {
			return ClassUUID
		}
		return ClassSerial
	case has("ppid"):
		return ClassPPID
	case has("expservicecode", "expressservicecode", "express_service_code"):
		return ClassESC
	case has("servicetag", "service_tag") || k == "systemnodeid":
		return ClassTag
	case has("assettag", "asset_tag"):
		return ClassAsset
	case has("licensekey", "license_key"):
		return ClassLicense
	case has("serial", "productsn"):
		return ClassSerial
	case has("sysname", "hostname", "fqdn", "remsysname") || strings.HasSuffix(k, "systemname") ||
		k == "pduname" || k == "remote_sys_name":
		return ClassHost
	case has("syslocation", "datacentername", "roomname", "aislename", "rackname"):
		return ClassLocation
	case has("syscontact") || k == "contact":
		return ClassContact
	case has("ifalias") || k == "alias":
		if interfaceName(value) {
			return ""
		}
		return ClassAlias
	case has("remportdesc") || k == "remote_port_desc":
		if interfaceName(value) {
			return ""
		}
		return ClassPortDesc
	}
	return ""
}

var (
	ifaceRe = regexp.MustCompile(`(?i)^(ethernet|gigabitethernet|tengigabitethernet|twentyfivegige|fortygige|fortygigabitethernet|hundredgige|hundredgigabitethernet|eth|ge|te|xe|et|gi|fa|po|port-channel|vlan|mgmt|management|port|nic|lan|bond|eno|ens|enp)[ \-]?\d[\d/:.\-]*$`)
	// "Embedded ALOM, Port 1", "NIC Port 2": a vendor's generic port label.
	genericPortRe = regexp.MustCompile(`^[A-Za-z][A-Za-z ,]*\bPort \d+$`)
)

func interfaceName(v string) bool {
	t := strings.TrimSpace(v)
	return ifaceRe.MatchString(t) || genericPortRe.MatchString(t)
}

// trivialValues never identify anything: they are left as they are.
var trivialValues = map[string]bool{
	"not applicable": true, "not available": true, "n/a": true, "na": true, "--na--": true,
	"none": true, "unknown": true, "not advertised": true, "not specified": true, "not set": true,
	"to be filled by o.e.m.": true, "default string": true, "contact support": true,
	"localhost": true, "default": true, "not installed": true, "empty": true,
}

func trivial(v string) bool {
	t := strings.TrimSpace(v)
	if t == "" || trivialValues[strings.ToLower(t)] {
		return true
	}
	// 0x0000, 00:00:00:00:00:00, XXXXX-XXXXX, FF:FF:FF:FF:FF:FF
	zeroish, ffish := true, true
	for i, r := range t {
		if i == 1 && (r == 'x' || r == 'X') && t[0] == '0' {
			continue
		}
		switch {
		case strings.ContainsRune(":-. ", r):
		case r == '0' || r == 'X' || r == 'x':
			ffish = false
		case r == 'F' || r == 'f':
			zeroish = false
		default:
			return false
		}
	}
	return zeroish || ffish
}

// isPlaceholder reports values this sanitizer, or an earlier hand edit, already wrote.
func isPlaceholder(v string) bool {
	t := strings.ToUpper(strings.TrimSpace(v))
	if strings.HasPrefix(t, placeholderWord) || strings.Contains(t, "EXAMPLE.INVALID") {
		return true
	}
	h := strings.TrimPrefix(hexOnly(t), "0X")
	switch {
	case isMAC(v):
		// 02:00:00:00:xx:xx is ours; 00:00:00:00:00:xx was written by hand.
		return strings.HasPrefix(h, "02000000") || strings.HasPrefix(h, "0000000000")
	case isUUID(v):
		return strings.HasPrefix(h, "00000000000040008000")
	case len(h) == 16 && strings.HasPrefix(h, "5000DDDD"):
		return true
	}
	return testNet(t)
}

func testNet(ip string) bool {
	return strings.HasPrefix(ip, "192.0.2.") || strings.HasPrefix(ip, "198.51.100.") || strings.HasPrefix(ip, "203.0.113.")
}

// hexOnly upper-cases v and drops everything that is not a hex digit, after an
// optional 0x prefix.
func hexOnly(v string) string {
	v = strings.TrimSpace(v)
	if len(v) > 2 && (v[:2] == "0x" || v[:2] == "0X") {
		v = v[2:]
	}
	var b strings.Builder
	for _, r := range strings.ToUpper(v) {
		if (r >= '0' && r <= '9') || (r >= 'A' && r <= 'F') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func hexDigits(v string) int {
	t := strings.TrimSpace(v)
	if len(t) > 2 && (t[:2] == "0x" || t[:2] == "0X") {
		t = t[2:]
	}
	for _, r := range t {
		if !isHex(byte(r)) {
			return -1
		}
	}
	return len(t)
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// isMAC: 12 hex digits, bare, after 0x, or in pairs (or Cisco quads) split by
// one consistent separator.
func isMAC(v string) bool {
	t := strings.TrimSpace(v)
	if hexDigits(t) == 12 {
		return true
	}
	if len(t) == 17 {
		sep := t[2]
		if !strings.ContainsRune(":- .", rune(sep)) {
			return false
		}
		for i := 0; i < 17; i++ {
			if i%3 == 2 {
				if t[i] != sep {
					return false
				}
			} else if !isHex(t[i]) {
				return false
			}
		}
		return true
	}
	if len(t) == 14 && t[4] == '.' && t[9] == '.' {
		return hexOnly(t) != "" && len(hexOnly(t)) == 12 && strings.Count(t, ".") == 2
	}
	return false
}

var uuidRe = regexp.MustCompile(`^(?:0[xX])?[0-9A-Fa-f]{8}-?[0-9A-Fa-f]{4}-?[0-9A-Fa-f]{4}-?[0-9A-Fa-f]{4}-?[0-9A-Fa-f]{12}$`)

func isUUID(v string) bool { return uuidRe.MatchString(strings.TrimSpace(v)) }

// canon is the key a value is saved under: hex classes by digits, the rest
// trimmed and upper-cased.
func canon(class Class, v string) string {
	if hexClass(class) {
		return hexOnly(v)
	}
	if class == ClassIP {
		return strings.TrimSpace(v)
	}
	return strings.ToUpper(strings.TrimSpace(v))
}

// applyFormat writes placeholder p in the shape of original: same separator,
// case and 0x prefix for hex classes, same surrounding whitespace otherwise.
func applyFormat(class Class, original, p string) string {
	lead := original[:len(original)-len(strings.TrimLeft(original, " \t"))]
	trail := original[len(strings.TrimRight(original, " \t")):]
	core := strings.TrimSpace(original)
	if !hexClass(class) {
		return lead + p + trail
	}
	digits := hexOnly(p)
	lower := strings.ToLower(core) == core && strings.ToUpper(core) != core
	prefix := ""
	if len(core) > 2 && (core[:2] == "0x" || core[:2] == "0X") {
		prefix, core = core[:2], core[2:]
	}
	var b strings.Builder
	b.WriteString(prefix)
	di := 0
	for i := 0; i < len(core) && di < len(digits); i++ {
		if isHex(core[i]) {
			b.WriteByte(digits[di])
			di++
		} else {
			b.WriteByte(core[i])
		}
	}
	b.WriteString(digits[di:])
	out := b.String()
	if lower {
		out = strings.ToLower(out)
	}
	return lead + out + trail
}

// Dell PPID: country, part number, manufacturer, date code, sequence, revision.
var ppidRe = regexp.MustCompile(`^[A-Z]{2}-?0[0-9A-Z]{5}-?[0-9A-Z]{5}-?[0-9A-Z]{3}-?[0-9A-Z]{4}-?[A-Z][0-9]{2}$`)

// CIM datetime as Dell iDRAC writes it: yyyymmddHHMMSS.mmmmmm±UUU (minutes).
var cimTimeRe = regexp.MustCompile(`^(\d{14})\.(\d{6})([+-])(\d{3})$`)

// cimToUTC rewrites a CIM datetime with a non-zero offset as the same instant in UTC.
func cimToUTC(v string) (string, bool) {
	m := cimTimeRe.FindStringSubmatch(v)
	if m == nil || m[4] == "000" {
		return v, false
	}
	t, err := parseCompact(m[1])
	if err != nil {
		return v, false
	}
	minutes, _ := strconv.Atoi(m[4])
	if m[3] == "+" {
		minutes = -minutes
	}
	t = t.Add(timeMinutes(minutes))
	return t.Format("20060102150405") + "." + m[2] + "+000", true
}

// Pattern rules: identifier shapes found anywhere in a value.
var (
	macSubRe   = regexp.MustCompile(`[0-9A-Fa-f]{2}[:-][0-9A-Fa-f]{2}(?:[:-][0-9A-Fa-f]{2}){4}`)
	uuidSubRe  = regexp.MustCompile(`[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}`)
	ipv4SubRe  = regexp.MustCompile(`\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}`)
	emailSubRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	fqdnSubRe  = regexp.MustCompile(`(?i)[a-z0-9][a-z0-9-]*(?:\.[a-z0-9-]+)*\.(?:com|net|org|io|in|co|ai|cloud|local|lan|corp|internal|intra|biz|info|us|uk|eu|de|nl|sg|au|jp|cn)\b`)
)

// publicDomains are vendor and standards domains that identify no site.
var publicDomains = []string{
	"dell.com", "dellemc.com", "hpe.com", "hp.com", "lenovo.com", "supermicro.com", "intel.com",
	"raritan.com", "panduit.com", "vertiv.com", "geistglobal.com", "broadcom.com", "microsoft.com",
	"redhat.com", "vmware.com", "dmtf.org", "ietf.org", "iana.org", "snmp.com", "net-snmp.org",
	"example.com", "example.net", "example.org",
}

func publicDomain(host string) bool {
	h := strings.ToLower(host)
	for _, d := range publicDomains {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// urlContext: the address is written as a URL host or after an @.
func urlContext(value string, i int) bool {
	return strings.HasSuffix(value[:i], "://") || strings.HasSuffix(value[:i], "@")
}

// versionKey reports labels whose dotted numbers are versions, not addresses.
func versionKey(key string) bool {
	k := strings.ToLower(key)
	for _, s := range []string{"version", "rev", "firmware", "fw", "release", "build", "oid", "objectid"} {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

// ipAt reports whether value[i:j], a dotted quad, is an address: octets in
// range, not part of a longer dotted number (an OID or a version), and not
// introduced by a version word.
func ipAt(value string, i, j int) bool {
	if i > 0 && (value[i-1] == '.' || isDigit(value[i-1])) {
		return false
	}
	if j < len(value) && (isDigit(value[j]) || (value[j] == '.' && j+1 < len(value) && isDigit(value[j+1]))) {
		return false
	}
	// 3.3.10.5-43736: a version with a build number.
	if j+1 < len(value) && value[j] == '-' && isDigit(value[j+1]) {
		return false
	}
	ip := value[i:j]
	for _, part := range strings.Split(ip, ".") {
		if n, err := strconv.Atoi(part); err != nil || n > 255 {
			return false
		}
	}
	if ip == "0.0.0.0" || strings.HasPrefix(ip, "127.") || strings.HasPrefix(ip, "255.") || testNet(ip) {
		return false
	}
	before := strings.ToLower(value[max(0, i-16):i])
	for _, w := range []string{"version", "ver ", "ver:", "rev", "firmware", "fw ", "v"} {
		if strings.HasSuffix(strings.TrimRight(before, " :"), strings.TrimRight(w, " :")) {
			return false
		}
	}
	return true
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isAlnum(c byte) bool {
	return isDigit(c) || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
