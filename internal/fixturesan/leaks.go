// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package fixturesan

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
)

// Finding is one leak. Sample never holds more than the first three
// characters of the matched text.
type Finding struct {
	Check  string `json:"check"`
	Path   string `json:"path"`
	Line   int    `json:"line,omitempty"`
	Key    string `json:"key,omitempty"`
	Sample string `json:"sample,omitempty"`
}

func (f Finding) String() string {
	s := fmt.Sprintf("%-8s %s", f.Check, f.Path)
	if f.Line > 0 {
		s += fmt.Sprintf(":%d", f.Line)
	}
	if f.Key != "" {
		s += "  " + f.Key
	}
	if f.Sample != "" {
		s += "  " + f.Sample
	}
	return s
}

func short(v string) string {
	if len(v) <= 3 {
		return "…"
	}
	return v[:3] + "…"
}

// Checker runs the release checks.
//
//	S-RESAN  the sanitizer, run on this file alone with an empty state, would
//	         still change it: a rule was not applied (a file never sanitized,
//	         or sanitized before the rule existed)
//	S-KNOWN  an identifier saved in the state is still present (needs a state)
//	S-HEX    0x-hex that decodes to a serial-like token
//	S-TZ     a Dell CIM time that is not UTC
//	S-PARSE  a sample line the sanitizer cannot read, so it was not sanitized
//	S-DENY   a term from the deny list (site, customer and lab names kept outside
//	         the public repository)
type Checker struct {
	Known *Sanitizer // optional: saved identifiers
	Deny  []string   // optional: case-insensitive terms
}

// CheckFile checks one fixture file.
func (c *Checker) CheckFile(path string, format Format, data []byte) []Finding {
	var out []Finding
	add := func(f Finding) {
		f.Path = path
		out = append(out, f)
	}

	fresh := New(NewState())
	fresh.Collect(format, data)
	if _, keys := fresh.Rewrite(format, data); len(keys) > 0 {
		for _, k := range keys {
			if k == "" {
				k = "<value>"
			}
			add(Finding{Check: "S-RESAN", Key: k})
		}
	}

	for n, line := range bytes.Split(data, []byte("\n")) {
		lineNo := n + 1
		if format == FormatProm && unparsedSample(line) {
			add(Finding{Check: "S-PARSE", Line: lineNo})
		}
		if format == FormatSnmprec && unparsedRecord(line) {
			add(Finding{Check: "S-PARSE", Line: lineNo})
		}
		seen := map[string]bool{}
		forEachValue(format, line, func(key, value string) string {
			report := func(check, sample string) {
				if !seen[check+key] {
					seen[check+key] = true
					add(Finding{Check: check, Line: lineNo, Key: key, Sample: sample})
				}
			}
			if c.Known != nil && c.Known.Known(value) {
				report("S-KNOWN", "")
			}
			if m := cimTimeRe.FindStringSubmatch(value); m != nil && m[4] != "000" {
				report("S-TZ", m[3]+m[4])
			}
			if dec, ok := decodeHexDisplay(value); ok && !descriptiveKey(key) && serialToken(dec) {
				report("S-HEX", short(value))
			}
			return value
		})
	}
	if len(c.Deny) > 0 {
		deny := &Checker{Deny: c.Deny}
		out = append(out, deny.CheckText(path, data)...)
	}
	return out
}

// CheckText looks for deny-list terms, and saved identifiers when a state is
// loaded, in any text file: docs, code, configs.
func (c *Checker) CheckText(path string, data []byte) []Finding {
	var out []Finding
	if c.Known != nil {
		for n, line := range strings.Split(string(data), "\n") {
			if c.Known.Known(line) {
				out = append(out, Finding{Check: "S-KNOWN", Path: path, Line: n + 1})
			}
		}
	}
	if len(c.Deny) == 0 {
		return out
	}
	lower := bytes.ToLower(data)
	for i, term := range c.Deny {
		t := []byte(strings.ToLower(term))
		if len(t) == 0 {
			continue
		}
		if at := bytes.Index(lower, t); at >= 0 {
			line := bytes.Count(data[:at], []byte("\n")) + 1
			out = append(out, Finding{Check: "S-DENY", Path: path, Line: line, Sample: fmt.Sprintf("term #%d", i+1)})
		}
	}
	return out
}

var sampleRe = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*(\{.*\})?\s+\S+`)

// unparsedSample: a sample line with labels that promLine cannot read.
func unparsedSample(line []byte) bool {
	s := strings.TrimRight(string(line), "\r")
	if s == "" || s[0] == '#' {
		return false
	}
	open := strings.IndexByte(s, '{')
	if open < 0 {
		return !sampleRe.MatchString(s)
	}
	_, _, ok := parseLabels(s, open+1)
	return !ok
}

// unparsedRecord: a non-empty, non-comment snmprec line snmprecFields rejects.
func unparsedRecord(line []byte) bool {
	s := strings.TrimRight(string(line), "\r")
	if strings.TrimSpace(s) == "" || strings.HasPrefix(strings.TrimSpace(s), "#") {
		return false
	}
	_, _, _, _, ok := snmprecFields(s)
	return !ok
}

var tokenRe = regexp.MustCompile(`[A-Za-z0-9]{6,}`)

// serialToken: decoded text that is mostly one token with letters and digits.
func serialToken(text string) bool {
	best := ""
	for _, t := range tokenRe.FindAllString(text, -1) {
		if len(t) > len(best) {
			best = t
		}
	}
	return best != "" && len(best)*2 >= len(text) && strongToken(best) &&
		!strings.HasPrefix(strings.ToUpper(best), placeholderWord)
}

// descriptiveKey: labels that hold product text (PCI device names such as
// "G200eR2"), where a model number looks like a serial.
func descriptiveKey(key string) bool {
	k := strings.ToLower(key)
	return strings.Contains(k, "description") || strings.Contains(k, "manufacturer") || strings.Contains(k, "fqdd")
}
