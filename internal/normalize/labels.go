// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize

import (
	"encoding/hex"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

var extractRegexps sync.Map // pattern → *regexp.Regexp

// compileExtract compiles an extract regex once; packs are validated at load,
// so the engine can rely on the cached result.
func compileExtract(pattern string) (*regexp.Regexp, error) {
	if re, ok := extractRegexps.Load(pattern); ok {
		return re.(*regexp.Regexp), nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	extractRegexps.Store(pattern, re)
	return re, nil
}

// applyExtract fills each rule's label from the first capture group of its
// regex over the From label, unless the label already has a value.
func applyExtract(labels map[string]string, rules []Extract) {
	for _, ex := range rules {
		if labels[ex.Label] != "" {
			continue
		}
		src := labels[ex.From]
		if src == "" {
			continue
		}
		re, err := compileExtract(ex.Regex)
		if err != nil {
			continue
		}
		if m := re.FindStringSubmatch(src); len(m) > 1 && strings.TrimSpace(m[1]) != "" {
			labels[ex.Label] = strings.TrimSpace(m[1])
		}
	}
}

// applyDecodeOctets rewrites hex-rendered labels by their declared type.
func applyDecodeOctets(labels map[string]string, rules []DecodeOctets) {
	for _, r := range rules {
		if v, ok := decodeOctets(labels[r.Label], labels[r.TypeFrom]); ok {
			labels[r.Label] = v
		}
	}
}

// decodeOctets decodes a "0x…" hex string by its LLDP subtype name. The
// network address subtype starts with an IANA address family byte
// (1 = IPv4, 2 = IPv6). It reports false when it leaves the value alone.
func decodeOctets(value, typ string) (string, bool) {
	if typ == "" || !strings.HasPrefix(value, "0x") {
		return "", false
	}
	raw, err := hex.DecodeString(value[2:])
	if err != nil || len(raw) == 0 {
		return "", false
	}
	switch typ {
	case "macAddress":
		if len(raw) != 6 {
			return "", false
		}
		return fmt.Sprintf("%02X:%02X:%02X:%02X:%02X:%02X", raw[0], raw[1], raw[2], raw[3], raw[4], raw[5]), true
	case "networkAddress":
		if len(raw) < 2 {
			return "", false
		}
		addr, ok := netip.AddrFromSlice(raw[1:])
		if !ok || (raw[0] != 1 || !addr.Is4()) && (raw[0] != 2 || !addr.Is6()) {
			return "", false
		}
		return addr.String(), true
	default:
		text := strings.TrimRight(string(raw), "\x00")
		if text == "" || !utf8.ValidString(text) {
			return "", false
		}
		for _, r := range text {
			if !unicode.IsPrint(r) {
				return "", false
			}
		}
		return text, true
	}
}

// isTemplate reports a label value written as a template ("{a}.{b}").
func isTemplate(s string) bool {
	return strings.Contains(s, "{") && strings.Contains(s, "}")
}

// renderTemplate replaces each {name} with the first non-empty value among
// the given maps. It returns false when a placeholder has no value.
func renderTemplate(tmpl string, sources ...map[string]string) (string, bool) {
	var b strings.Builder
	rest := tmpl
	for {
		open := strings.IndexByte(rest, '{')
		if open < 0 {
			b.WriteString(rest)
			return b.String(), true
		}
		end := strings.IndexByte(rest[open:], '}')
		if end < 0 {
			b.WriteString(rest)
			return b.String(), true
		}
		b.WriteString(rest[:open])
		name := rest[open+1 : open+end]
		value := ""
		for _, src := range sources {
			if v := src[name]; v != "" {
				value = v
				break
			}
		}
		if value == "" {
			return "", false
		}
		b.WriteString(value)
		rest = rest[open+end+1:]
	}
}

// trimNULLabels drops trailing NUL bytes from raw label values. Some agents
// send C strings with the terminator included (Panduit G5 breaker names come
// back as "B3\x00"). The input is not modified: a series is copied only when
// one of its values changes.
func trimNULLabels(raw []promutil.Series) []promutil.Series {
	var out []promutil.Series
	for i, s := range raw {
		var labels map[string]string
		for k, v := range s.Labels {
			t := strings.TrimRight(v, "\x00")
			if t == v {
				continue
			}
			if labels == nil {
				labels = make(map[string]string, len(s.Labels))
				for k2, v2 := range s.Labels {
					labels[k2] = v2
				}
			}
			labels[k] = t
		}
		if labels == nil {
			continue
		}
		if out == nil {
			out = append([]promutil.Series(nil), raw...)
		}
		out[i].Labels = labels
	}
	if out == nil {
		return raw
	}
	return out
}
