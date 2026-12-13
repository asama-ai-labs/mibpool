// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package fixturesan

import (
	"bytes"
	"encoding/hex"
	"net"
	"strings"
)

// valueFunc sees one label (or walk) value with its key and returns the value to write.
type valueFunc func(key, value string) string

// forEachValue calls fn for every value in data and returns data with the
// values fn changed. Lines fn leaves alone are copied byte for byte.
func forEachValue(format Format, data []byte, fn valueFunc) []byte {
	lines := bytes.SplitAfter(data, []byte("\n"))
	var out bytes.Buffer
	out.Grow(len(data))
	for _, line := range lines {
		switch format {
		case FormatProm:
			out.Write(promLine(line, fn))
		case FormatWalk:
			out.Write(walkLine(line, fn))
		case FormatText:
			out.Write(textLine(line, fn))
		case FormatSnmprec:
			out.Write(snmprecLine(line, fn))
		default:
			out.Write(line)
		}
	}
	return out.Bytes()
}

// promLine rewrites the label values of one sample line. Comments, and lines
// it cannot parse, are returned unchanged; CheckFile reports the latter.
func promLine(line []byte, fn valueFunc) []byte {
	s := string(line)
	if strings.HasPrefix(s, "#") {
		return line
	}
	open := strings.IndexByte(s, '{')
	if open < 0 || strings.ContainsAny(s[:open], " \t") {
		return line
	}
	labels, end, ok := parseLabels(s, open+1)
	if !ok {
		return line
	}
	var b strings.Builder
	b.WriteString(s[:open+1])
	changed := false
	for i, l := range labels {
		if i > 0 {
			b.WriteByte(',')
		}
		nv := fn(l.name, l.value)
		b.WriteString(l.name)
		b.WriteString(`="`)
		if nv != l.value {
			changed = true
			b.WriteString(escapeLabel(nv))
		} else {
			b.WriteString(l.raw)
		}
		b.WriteByte('"')
	}
	if !changed {
		return line
	}
	b.WriteString(s[end:])
	return []byte(b.String())
}

type label struct {
	name, value, raw string
}

// parseLabels reads name="value" pairs from s[i:] up to the closing brace and
// returns the index of that brace.
func parseLabels(s string, i int) ([]label, int, bool) {
	var out []label
	for {
		for i < len(s) && (s[i] == ' ' || s[i] == ',') {
			i++
		}
		if i >= len(s) {
			return nil, 0, false
		}
		if s[i] == '}' {
			return out, i, true
		}
		eq := strings.IndexByte(s[i:], '=')
		if eq < 0 {
			return nil, 0, false
		}
		name := strings.TrimSpace(s[i : i+eq])
		i += eq + 1
		if i >= len(s) || s[i] != '"' {
			return nil, 0, false
		}
		i++
		start := i
		var v strings.Builder
		for ; i < len(s) && s[i] != '"'; i++ {
			if s[i] == '\\' && i+1 < len(s) {
				switch s[i+1] {
				case '\\':
					v.WriteByte('\\')
				case '"':
					v.WriteByte('"')
				case 'n':
					v.WriteByte('\n')
				default:
					v.WriteByte('\\')
					v.WriteByte(s[i+1])
				}
				i++
				continue
			}
			v.WriteByte(s[i])
		}
		if i >= len(s) {
			return nil, 0, false
		}
		out = append(out, label{name: name, value: v.String(), raw: s[start:i]})
		i++
	}
}

func escapeLabel(v string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return r.Replace(v)
}

// walkLine rewrites the value of one "  .<oid> = [TYPE: ]value" line.
func walkLine(line []byte, fn valueFunc) []byte {
	s := string(line)
	trim := strings.TrimLeft(s, " \t")
	if strings.HasPrefix(trim, "#") || strings.HasPrefix(trim, "---") {
		return line
	}
	sep := strings.Index(s, " = ")
	if sep < 0 {
		return line
	}
	head, rest := s[:sep+3], s[sep+3:]
	body := strings.TrimRight(rest, "\r\n")
	tail := rest[len(body):]
	prefix, typ := "", ""
	if t, v, ok := strings.Cut(body, ": "); ok && isWalkType(t) {
		prefix, typ, body = t+": ", t, v
	}
	quoted := len(body) >= 2 && body[0] == '"' && body[len(body)-1] == '"'
	if quoted {
		body = body[1 : len(body)-1]
	}
	nv := fn(typ, body)
	if nv == body {
		return line
	}
	if quoted {
		nv = `"` + nv + `"`
	}
	return []byte(head + prefix + nv + tail)
}

func isWalkType(t string) bool {
	switch t {
	case "STRING", "Hex-STRING", "OID", "IpAddress", "INTEGER", "Gauge32", "Counter32",
		"Counter64", "Timeticks", "Opaque", "BITS", "Network Address":
		return true
	}
	return false
}

// snmprecTypes maps snmprec ASN.1 tags to the snmpwalk type names the rules
// key on, so a value is treated the same in both recording formats.
var snmprecTypes = map[string]string{
	"2": "INTEGER", "4": "STRING", "6": "OID", "64": "IpAddress", "65": "Counter32",
	"66": "Gauge32", "67": "Timeticks", "68": "Opaque", "70": "Counter64",
}

// snmprecLine rewrites the value of one "<oid>|<tag>|<value>" line. A tag
// ending in "x" holds hex: printable OCTET STRING bytes are passed as text,
// other bytes as an snmpwalk Hex-STRING ("AA BB CC"), and an IpAddress as
// dotted quad. The result is written back in the line's own encoding.
// Numeric types are left alone, and so are lines snmprecFields cannot read;
// CheckFile reports the latter (S-PARSE).
func snmprecLine(line []byte, fn valueFunc) []byte {
	s := string(line)
	if strings.HasPrefix(strings.TrimSpace(s), "#") {
		return line
	}
	oid, tag, val, tail, ok := snmprecFields(s)
	if !ok {
		return line
	}
	isHex := strings.HasSuffix(tag, "x")
	typ := snmprecTypes[strings.TrimSuffix(tag, "x")]
	switch typ {
	case "INTEGER", "Counter32", "Gauge32", "Timeticks", "Counter64":
		return line
	}
	head := oid + "|" + tag + "|"
	if !isHex {
		nv := fn(typ, val)
		if nv == val {
			return line
		}
		return []byte(head + nv + tail)
	}
	b, err := hex.DecodeString(val)
	if err != nil {
		return line
	}
	upper := strings.ToUpper(val) == val
	enc := func(b []byte) string {
		h := hex.EncodeToString(b)
		if upper {
			h = strings.ToUpper(h)
		}
		return h
	}
	var nv string
	switch {
	case typ == "IpAddress" && len(b) == 4:
		ip := net.IP(b).String()
		out := fn(typ, ip)
		if out == ip {
			return line
		}
		p := net.ParseIP(out).To4()
		if p == nil {
			return line
		}
		nv = enc(p)
	case printable(b):
		text := string(b)
		out := fn("STRING", text)
		if out == text {
			return line
		}
		nv = enc([]byte(out))
	default:
		disp := hexDisplay(b, upper)
		out := fn("Hex-STRING", disp)
		if out == disp {
			return line
		}
		nb, err := hex.DecodeString(strings.ReplaceAll(out, " ", ""))
		if err != nil {
			return line
		}
		nv = enc(nb)
	}
	return []byte(head + nv + tail)
}

// snmprecFields splits one recording line. It fails for a tag it does not
// know, an snmpsim variation module ("4:numeric") and a hex value that does
// not decode: the sanitizer cannot see inside those.
func snmprecFields(s string) (oid, tag, val, tail string, ok bool) {
	oid, rest, ok := strings.Cut(s, "|")
	if !ok {
		return "", "", "", "", false
	}
	tag, rest, ok = strings.Cut(rest, "|")
	if !ok {
		return "", "", "", "", false
	}
	if _, known := snmprecTypes[strings.TrimSuffix(tag, "x")]; !known {
		return "", "", "", "", false
	}
	val = strings.TrimRight(rest, "\r\n")
	if strings.HasSuffix(tag, "x") {
		if _, err := hex.DecodeString(val); err != nil {
			return "", "", "", "", false
		}
	}
	return oid, tag, val, rest[len(val):], true
}

func printable(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

// hexDisplay writes b the way snmpwalk shows a Hex-STRING: "AA BB CC".
func hexDisplay(b []byte, upper bool) string {
	parts := make([]string, len(b))
	for i, c := range b {
		parts[i] = hex.EncodeToString([]byte{c})
		if upper {
			parts[i] = strings.ToUpper(parts[i])
		}
	}
	return strings.Join(parts, " ")
}

// textLine passes a whole line of free text. Rewrite of FormatText replaces
// only identifiers already saved in the state: Collect is not run on it, so
// no rule guesses at prose.
func textLine(line []byte, fn valueFunc) []byte {
	s := string(line)
	body := strings.TrimRight(s, "\r\n")
	nv := fn(textKey, body)
	if nv == body {
		return line
	}
	return []byte(nv + s[len(body):])
}

// textKey marks a value that is a line of free text.
const textKey = "\x00text"
