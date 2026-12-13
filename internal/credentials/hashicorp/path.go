// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package hashicorp

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"unicode"
)

const (
	ipPlaceholder       = "{{ip}}"
	hostnamePlaceholder = "{{hostname}}"
	serialPlaceholder   = "{{serialnumber}}"
)

// placeholders lists every token a path template may use. Longer tokens first
// so that a prefix match cannot split one.
var placeholders = []string{serialPlaceholder, hostnamePlaceholder, ipPlaceholder}

// pathName holds the values substituted into a path template.
type pathName struct {
	IP           string
	Hostname     string
	SerialNumber string
}

// templateError is a problem with the configured template or path. It is a
// configuration error, reported at startup.
type templateError struct{ reason string }

func (e *templateError) Error() string { return e.reason }

// fieldError means a request value (hostname or serial number) is missing or
// cannot be used as a path segment. The message never includes the value.
type fieldError struct {
	Field   string
	Invalid bool
}

func (e *fieldError) Error() string {
	if e.Invalid {
		return e.Field + " is not a valid path segment"
	}
	return e.Field + " is required by the path template"
}

// ValidatePathTemplate accepts literal text plus {{ip}}, {{hostname}}, and
// {{serialnumber}}. The literal text may contain "/" to reach a subfolder such
// as "abc@gmail.com/{{ip}}". It may not contain empty segments, "." or ".."
// segments, whitespace, control characters, or any of \ ? # { }.
func ValidatePathTemplate(tmpl string) error {
	_, err := renderPath(tmpl, pathName{IP: "192.0.2.1", Hostname: "host", SerialNumber: "serial"}, true)
	var te *templateError
	if errors.As(err, &te) {
		return fmt.Errorf("credentials.hashicorp.path_template is invalid: %s", te.reason)
	}
	if err != nil {
		return fmt.Errorf("credentials.hashicorp.path_template is invalid")
	}
	return nil
}

// ValidateDefaultPath accepts a literal path. Placeholders are not allowed.
func ValidateDefaultPath(path string) error {
	if strings.Contains(path, "{{") || strings.Contains(path, "}}") {
		return fmt.Errorf("credentials.hashicorp.default_path is invalid: placeholders are not allowed")
	}
	if err := checkLiteral(path); err != nil {
		return fmt.Errorf("credentials.hashicorp.default_path is invalid: %s", err.reason)
	}
	return checkSegments(path, "credentials.hashicorp.default_path")
}

// renderPath substitutes the placeholders that appear in tmpl. A placeholder
// that is absent does not need its value. With strictIP the IP must parse.
func renderPath(tmpl string, name pathName, strictIP bool) (string, error) {
	tmpl = strings.TrimSpace(tmpl)
	if tmpl == "" {
		return "", &templateError{"template is empty"}
	}
	literal, err := templateLiteral(tmpl)
	if err != nil {
		return "", err
	}
	if err := checkLiteral(literal); err != nil {
		return "", err
	}
	// Segment rules apply to the template itself, so that "a//{{ip}}" and
	// "../{{ip}}" are caught before any value is substituted.
	if err := checkTemplateSegments(tmpl); err != nil {
		return "", err
	}

	values := map[string]string{
		ipPlaceholder:       name.IP,
		hostnamePlaceholder: name.Hostname,
		serialPlaceholder:   name.SerialNumber,
	}
	rendered := tmpl
	for _, token := range placeholders {
		if !strings.Contains(tmpl, token) {
			continue
		}
		value := strings.TrimSpace(values[token])
		if token == ipPlaceholder && strictIP && net.ParseIP(value) == nil {
			return "", &fieldError{Field: "ip", Invalid: true}
		}
		if value == "" {
			return "", &fieldError{Field: fieldOf(token)}
		}
		if !validValue(value) {
			return "", &fieldError{Field: fieldOf(token), Invalid: true}
		}
		rendered = strings.ReplaceAll(rendered, token, value)
	}
	if err := checkSegments(rendered, ""); err != nil {
		return "", &templateError{"rendered path is invalid"}
	}
	return rendered, nil
}

// templateLiteral returns the template with every placeholder removed, and
// rejects an unknown placeholder or a stray brace.
func templateLiteral(tmpl string) (string, error) {
	var literal strings.Builder
	rest := tmpl
	for {
		i := strings.Index(rest, "{{")
		if i < 0 {
			if strings.ContainsAny(rest, "{}") {
				return "", &templateError{"unbalanced or unsupported placeholder"}
			}
			literal.WriteString(rest)
			return literal.String(), nil
		}
		if strings.ContainsAny(rest[:i], "{}") {
			return "", &templateError{"unbalanced or unsupported placeholder"}
		}
		literal.WriteString(rest[:i])
		rest = rest[i:]
		token := ""
		for _, candidate := range placeholders {
			if strings.HasPrefix(rest, candidate) {
				token = candidate
				break
			}
		}
		if token == "" {
			return "", &templateError{"unsupported placeholder, use {{ip}}, {{hostname}} or {{serialnumber}}"}
		}
		rest = rest[len(token):]
	}
}

// checkLiteral rejects characters that are never allowed in the fixed text.
func checkLiteral(text string) *templateError {
	for _, r := range text {
		if unicode.IsControl(r) || unicode.IsSpace(r) || strings.ContainsRune(`\?#`, r) {
			return &templateError{`whitespace, control characters and \ ? # are not allowed`}
		}
	}
	return nil
}

func checkTemplateSegments(tmpl string) *templateError {
	for _, segment := range strings.Split(tmpl, "/") {
		switch segment {
		case "":
			return &templateError{"empty path segment (leading, trailing or doubled slash)"}
		case ".", "..":
			return &templateError{`"." and ".." segments are not allowed`}
		}
	}
	return nil
}

func checkSegments(path, where string) error {
	for _, segment := range strings.Split(path, "/") {
		if segment == "" || segment == "." || segment == ".." {
			if where == "" {
				return errors.New("invalid segment")
			}
			return fmt.Errorf("%s is invalid: empty, \".\" or \"..\" path segment", where)
		}
	}
	return nil
}

// validValue accepts a value substituted into a template. A value is one path
// segment: it may not contain "/", "..", whitespace, control characters, or
// any of \ ? # { }. This is what stops hostname=../other-tenant/x.
func validValue(value string) bool {
	if value == "." || strings.Contains(value, "..") {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) || unicode.IsSpace(r) || strings.ContainsRune(`/\?#{}`, r) {
			return false
		}
	}
	return true
}

func fieldOf(token string) string {
	switch token {
	case hostnamePlaceholder:
		return "hostname"
	case serialPlaceholder:
		return "serialnumber"
	default:
		return "ip"
	}
}

// normalizeMount trims spaces and outer slashes and rejects an unusable name.
// A mount may contain slashes ("tenants/abc").
func normalizeMount(mount string) (string, error) {
	mount = strings.Trim(strings.TrimSpace(mount), "/")
	if mount == "" {
		return "", errors.New("credentials.hashicorp.mount is required (set it, VAULT_MOUNT_PATH, or --credentials.hashicorp.mount)")
	}
	for _, r := range mount {
		if unicode.IsControl(r) || unicode.IsSpace(r) || strings.ContainsRune(`\?#{}`, r) {
			return "", errors.New("credentials.hashicorp.mount is invalid")
		}
	}
	for _, segment := range strings.Split(mount, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", errors.New("credentials.hashicorp.mount is invalid")
		}
	}
	return mount, nil
}

// normalizeIP strips a scheme, brackets, and port and requires an IP address.
// The result is the canonical form: IPv6 is compressed and lower case, so a
// secret for an IPv6 device must be stored under that spelling.
func normalizeIP(target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", &Error{Kind: KindTarget}
	}
	if i := strings.Index(target, "://"); i >= 0 {
		if !validScheme(target[:i]) {
			return "", &Error{Kind: KindTarget}
		}
		target = target[i+3:]
	}
	if cut := strings.IndexAny(target, "/?#"); cut >= 0 {
		target = target[:cut]
	}
	host := target
	if strings.HasPrefix(host, "[") {
		end := strings.Index(host, "]")
		if end <= 1 {
			return "", &Error{Kind: KindTarget}
		}
		rest := host[end+1:]
		if rest != "" && !strings.HasPrefix(rest, ":") {
			return "", &Error{Kind: KindTarget}
		}
		host = host[1:end]
	} else if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(host, ".")
	ip := net.ParseIP(host)
	if ip == nil {
		return "", &Error{Kind: KindTarget}
	}
	return ip.String(), nil
}

func validScheme(scheme string) bool {
	if scheme == "" {
		return false
	}
	for i, r := range scheme {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		case i > 0 && (r >= '0' && r <= '9' || r == '+' || r == '-' || r == '.'):
		default:
			return false
		}
	}
	return true
}
