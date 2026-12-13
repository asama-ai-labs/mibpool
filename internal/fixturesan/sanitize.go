// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

// Package fixturesan removes identifiers from SNMP fixtures before they are
// published: Prometheus text scraped from mibpool or snmp_exporter, and the
// snmpwalk text that snmp-replay replays.
//
// A run has two passes over every file. Collect finds identifiers: by label
// name (serials, service tags, MACs, host names, ...) and by shape anywhere in
// a value (MAC, UUID, IPv4, e-mail, DNS name, Dell PPID). Each new value gets
// a placeholder in State. Rewrite then replaces each label of an identifier
// class whole, and every saved identifier wherever it appears in another value,
// including inside 0x-hex display strings. Placeholders keep the shape of
// the original (MAC separators, 0x prefixes, UUID dashes, letter case), so the
// normalizer still parses them, and the same real value always gets the same
// placeholder, so series that join on a serial or MAC still join.
//
// Dell CIM event times are moved to UTC.
package fixturesan

import (
	"encoding/hex"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Sanitizer applies the rules with one State.
type Sanitizer struct {
	State *State

	matcher *matcher // rebuilt when State grows
	built   int
}

// New returns a sanitizer bound to st.
func New(st *State) *Sanitizer { return &Sanitizer{State: st} }

// Format says how a file is read.
type Format int

const (
	FormatUnknown Format = iota
	FormatProm           // Prometheus text exposition
	FormatWalk           // snmpwalk text: "<oid> = <value>"
	FormatText           // any text (docs, code): only saved identifiers are replaced
	FormatSnmprec        // snmpsim recording: "<oid>|<tag>|<value>"
)

// FormatOf picks the reader from the file name.
func FormatOf(path string) Format {
	switch {
	case strings.HasSuffix(path, ".prom"):
		return FormatProm
	case strings.HasSuffix(path, ".snmprec"):
		return FormatSnmprec
	case strings.HasSuffix(path, ".walk"),
		strings.HasSuffix(path, ".txt") && strings.Contains(filepath.ToSlash(path), "walks/"):
		return FormatWalk
	}
	return FormatUnknown
}

// Collect saves every identifier in data. Run it on every file before Rewrite.
func (s *Sanitizer) Collect(format Format, data []byte) {
	forEachValue(format, data, func(key, value string) string {
		s.collectValue(key, value)
		return value
	})
}

// Rewrite returns data with identifiers replaced, and the label names that changed.
func (s *Sanitizer) Rewrite(format Format, data []byte) ([]byte, []string) {
	changed := map[string]bool{}
	out := forEachValue(format, data, func(key, value string) string {
		nv := s.rewriteValue(key, value)
		if nv != value {
			changed[key] = true
		}
		return nv
	})
	keys := make([]string, 0, len(changed))
	for k := range changed {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return out, keys
}

func (s *Sanitizer) collectValue(key, value string) {
	if trivial(value) || isPlaceholder(value) {
		return
	}
	if c := keyClass(key, value); c != "" {
		core := canon(c, value)
		s.State.placeholder(c, core)
		if c == ClassHost {
			s.collectHostParts(core)
		}
		return
	}
	if ppidRe.MatchString(strings.TrimSpace(value)) {
		s.State.placeholder(ClassPPID, canon(ClassPPID, value))
		return
	}
	s.collectPatterns(key, value)
	if dec, ok := decodeHexDisplay(value); ok {
		s.collectPatterns(key, dec)
	}
}

// collectHostParts saves the host label and the domain of a DNS name, so a
// bare short name or the domain alone is found in free text too.
func (s *Sanitizer) collectHostParts(core string) {
	host, domain, ok := strings.Cut(core, ".")
	if !ok || !fqdnSubRe.MatchString(core) {
		return
	}
	if len(host) >= 4 {
		s.State.placeholder(ClassHost, host)
	}
	if strings.Contains(domain, ".") && !publicDomain(domain) {
		s.State.placeholder(ClassDomain, strings.ToUpper(domain))
	}
}

func (s *Sanitizer) collectPatterns(key, value string) {
	for _, m := range macSubRe.FindAllStringIndex(value, -1) {
		if boundedHex(value, m[0], m[1]) {
			mac := value[m[0]:m[1]]
			if !trivial(mac) && !isPlaceholder(mac) {
				s.State.placeholder(ClassMAC, canon(ClassMAC, mac))
			}
		}
	}
	for _, m := range uuidSubRe.FindAllStringIndex(value, -1) {
		if boundedHex(value, m[0], m[1]) {
			u := value[m[0]:m[1]]
			if !trivial(u) && !isPlaceholder(u) {
				s.State.placeholder(ClassUUID, canon(ClassUUID, u))
			}
		}
	}
	// A walk value has no label name, only its SNMP type: there an address
	// counts only when typed IpAddress or written in a URL.
	walk := key == "" || isWalkType(key)
	if !versionKey(key) {
		for _, m := range ipv4SubRe.FindAllStringIndex(value, -1) {
			if ipAt(value, m[0], m[1]) && (!walk || key == "IpAddress" || urlContext(value, m[0])) {
				s.State.placeholder(ClassIP, value[m[0]:m[1]])
			}
		}
	}
	for _, m := range emailSubRe.FindAllString(value, -1) {
		if !isPlaceholder(m) {
			s.State.placeholder(ClassEmail, strings.ToUpper(m))
		}
	}
	for _, m := range fqdnSubRe.FindAllStringIndex(value, -1) {
		name := value[m[0]:m[1]]
		if m[0] > 0 && value[m[0]-1] == '@' {
			continue // the domain of an e-mail address, saved above
		}
		if publicDomain(name) || isPlaceholder(name) || !strings.Contains(name, ".") {
			continue
		}
		// Mixed case is a Dell FQDD or a type name (Enclosure.Internal), not DNS.
		if name != strings.ToLower(name) && name != strings.ToUpper(name) {
			continue
		}
		// Only a dotted name with a letter in its first label: not 2.85.85.com
		if host, _, _ := strings.Cut(name, "."); strings.IndexFunc(host, func(r rune) bool { return r > '9' }) < 0 {
			continue
		}
		core := strings.ToUpper(name)
		s.State.placeholder(ClassHost, core)
		s.collectHostParts(core)
	}
}

func (s *Sanitizer) rewriteValue(key, value string) string {
	if key == textKey {
		return s.substitute(value)
	}
	if trivial(value) || isPlaceholder(value) {
		return value
	}
	if c := keyClass(key, value); c != "" {
		return applyFormat(c, value, s.State.placeholder(c, canon(c, value)))
	}
	if ppidRe.MatchString(strings.TrimSpace(value)) {
		return applyFormat(ClassPPID, value, s.State.placeholder(ClassPPID, canon(ClassPPID, value)))
	}
	if v, ok := cimToUTC(value); ok {
		return v
	}
	if dec, ok := decodeHexDisplay(value); ok {
		if nd := s.substitute(dec); nd != dec {
			return encodeHexDisplay(value, nd)
		}
		return value
	}
	return s.substitute(value)
}

// substitute replaces every saved identifier found in v.
func (s *Sanitizer) substitute(v string) string {
	m := s.currentMatcher()
	if m == nil {
		return v
	}
	return m.replace(v)
}

func (s *Sanitizer) currentMatcher() *matcher {
	if s.matcher == nil || s.built != s.State.Len() {
		s.matcher = newMatcher(s.State)
		s.built = s.State.Len()
	}
	return s.matcher
}

// Known reports whether v still holds an identifier saved in the state.
func (s *Sanitizer) Known(v string) bool {
	m := s.currentMatcher()
	if m == nil {
		return false
	}
	if m.replace(v) != v {
		return true
	}
	if dec, ok := decodeHexDisplay(v); ok {
		return m.replace(dec) != dec
	}
	return false
}

// matcher finds saved identifiers in free text.
type matcher struct {
	re    *regexp.Regexp
	index map[string]entry // upper-cased text, or hex digits for hex classes
}

func newMatcher(st *State) *matcher {
	entries := st.entries()
	var alts []string
	m := &matcher{index: map[string]entry{}}
	for _, e := range entries {
		var alt string
		switch {
		case hexClass(e.class):
			alt = hexPattern(e.class, e.core)
			if _, ok := m.index[e.core]; !ok {
				m.index[e.core] = e
			}
		case len(e.core) >= 4 || e.class == ClassIP:
			alt = regexp.QuoteMeta(e.core)
			if _, ok := m.index[strings.ToUpper(e.core)]; !ok {
				m.index[strings.ToUpper(e.core)] = e
			}
		default:
			continue
		}
		alts = append(alts, alt)
	}
	if len(alts) == 0 {
		return nil
	}
	m.re = regexp.MustCompile(`(?i)(?:` + strings.Join(alts, "|") + `)`)
	return m
}

// hexPattern matches the digits of a MAC, UUID or WWN with any separator.
func hexPattern(class Class, digits string) string {
	var b strings.Builder
	step := 2
	for i := 0; i < len(digits); i += step {
		if i > 0 {
			b.WriteString(`[:\-. ]?`)
		}
		b.WriteString(digits[i:min(i+step, len(digits))])
	}
	return b.String()
}

func (m *matcher) replace(v string) string {
	locs := m.re.FindAllStringIndex(v, -1)
	if len(locs) == 0 {
		return v
	}
	var b strings.Builder
	last := 0
	for _, loc := range locs {
		text := v[loc[0]:loc[1]]
		e, ok := m.index[strings.ToUpper(text)]
		if !ok {
			e, ok = m.index[hexOnly(text)]
		}
		if !ok || !m.bounded(e, v, loc[0], loc[1]) {
			continue
		}
		b.WriteString(v[last:loc[0]])
		b.WriteString(applyFormat(e.class, text, e.placeholder))
		last = loc[1]
	}
	b.WriteString(v[last:])
	return b.String()
}

// bounded decides whether a match stands alone enough to be the identifier.
func (m *matcher) bounded(e entry, v string, i, j int) bool {
	switch {
	case hexClass(e.class):
		return boundedHex(v, i, j)
	case e.class == ClassIP:
		return ipAt(v, i, j) || (i == 0 && j == len(v))
	}
	// A long token with letters and digits is a serial even inside another
	// token (iLO<serial>, <hex><serial>). Anything else must stand alone.
	if strongToken(e.core) {
		return true
	}
	// Free text an operator typed ("Provisioning", "External") is replaced
	// only where it is the whole value; as a word in other text it is common.
	switch e.class {
	case ClassAlias, ClassPortDesc, ClassLocation, ClassContact, ClassChassisID:
		return i == 0 && j == len(v)
	}
	before := i == 0 || !isAlnum(v[i-1])
	after := j == len(v) || !isAlnum(v[j])
	return before && after
}

func strongToken(core string) bool {
	letter, digit := false, false
	for i := 0; i < len(core); i++ {
		switch c := core[i]; {
		case isDigit(c):
			digit = true
		case c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z':
			letter = true
		}
	}
	return len(core) >= 6 && letter && digit
}

// boundedHex: the match is not part of a longer hex run.
func boundedHex(v string, i, j int) bool {
	if i > 0 && isHex(v[i-1]) && !(i >= 2 && (v[i-2:i] == "0x" || v[i-2:i] == "0X")) {
		return false
	}
	return j == len(v) || !isHex(v[j])
}

// decodeHexDisplay decodes snmp_exporter's 0x-hex form of a DisplayString
// when the bytes are printable text.
func decodeHexDisplay(v string) (string, bool) {
	if len(v) < 6 || (v[:2] != "0x" && v[:2] != "0X") || len(v)%2 != 0 {
		return "", false
	}
	b, err := hex.DecodeString(v[2:])
	if err != nil {
		return "", false
	}
	for _, c := range b {
		if c < 0x20 || c > 0x7e {
			return "", false
		}
	}
	return string(b), true
}

func encodeHexDisplay(original, text string) string {
	h := hex.EncodeToString([]byte(text))
	if strings.ToUpper(original[2:]) == original[2:] {
		h = strings.ToUpper(h)
	}
	return original[:2] + h
}

func parseCompact(s string) (time.Time, error) {
	return time.Parse("20060102150405", s)
}

func timeMinutes(n int) time.Duration { return time.Duration(n) * time.Minute }
