// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package hashicorp

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeIP(t *testing.T) {
	tests := []struct {
		in   string
		want string
		ok   bool
	}{
		{"10.1.2.3", "10.1.2.3", true},
		{"10.1.2.3:161", "10.1.2.3", true},
		{"tcp://10.1.2.3:161", "10.1.2.3", true},
		{"udp://10.1.2.3", "10.1.2.3", true},
		{"[2001:db8::1]:161", "2001:db8::1", true},
		// IPv6 is stored under its canonical, compressed, lower-case form.
		{"2001:0DB8:0:0:0:0:0:1", "2001:db8::1", true},
		{"10.1.2.3.", "10.1.2.3", true},
		{"", "", false},
		{"bmc.example.com", "", false},
		{"10.1.2.3/../x", "10.1.2.3", true}, // the path part is cut off, never used
		{"ftp@://10.1.2.3", "", false},
		{"[2001:db8::1", "", false},
		{"[::1]x", "", false},
	}
	for _, tt := range tests {
		got, err := normalizeIP(tt.in)
		if tt.ok != (err == nil) || got != tt.want {
			t.Errorf("normalizeIP(%q) = %q, %v; want %q ok=%v", tt.in, got, err, tt.want, tt.ok)
		}
	}
}

func TestValidatePathTemplate(t *testing.T) {
	good := []string{
		"{{ip}}",
		"pdu-{{ip}}",
		"abc@gmail.com/{{ip}}",
		"tenants/abc/{{hostname}}-{{serialnumber}}",
		"{{hostname}}/{{ip}}",
		"a/b/c/{{ip}}",
	}
	for _, tmpl := range good {
		if err := ValidatePathTemplate(tmpl); err != nil {
			t.Errorf("ValidatePathTemplate(%q) = %v", tmpl, err)
		}
	}
	bad := map[string]string{
		"":                       "empty",
		"   ":                    "empty",
		"/{{ip}}":                "empty path segment",
		"{{ip}}/":                "empty path segment",
		"a//{{ip}}":              "empty path segment",
		"../{{ip}}":              "..",
		"a/../{{ip}}":            "..",
		"./{{ip}}":               "..",
		"{{ip}}/..":              "..",
		"{{host}}":               "unsupported placeholder",
		"{{ip}":                  "placeholder",
		"{ip}}":                  "placeholder",
		"a b/{{ip}}":             "whitespace",
		"a\\b/{{ip}}":            "whitespace, control characters and",
		"a?x=1/{{ip}}":           "whitespace, control characters and",
		"a#b/{{ip}}":             "whitespace, control characters and",
		"a\n/{{ip}}":             "whitespace, control characters and",
		"{{ip}}{{unknown}}":      "unsupported placeholder",
		"{{IP}}":                 "unsupported placeholder",
		"tenant/{{ip}}/{{ip}}x{": "placeholder",
	}
	for tmpl, want := range bad {
		err := ValidatePathTemplate(tmpl)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ValidatePathTemplate(%q) = %v, want error containing %q", tmpl, err, want)
		}
	}
}

func TestValidateDefaultPath(t *testing.T) {
	for _, ok := range []string{"default", "abc@gmail.com/default", "shared/pdu-default"} {
		if err := ValidateDefaultPath(ok); err != nil {
			t.Errorf("ValidateDefaultPath(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"{{ip}}", "a/../b", "/default", "default/", "a//b", "a b", "a?b"} {
		if err := ValidateDefaultPath(bad); err == nil {
			t.Errorf("ValidateDefaultPath(%q) accepted", bad)
		}
	}
}

func TestRenderPath(t *testing.T) {
	name := pathName{IP: "10.1.2.3", Hostname: "node-a", SerialNumber: "SN1"}
	tests := []struct {
		tmpl string
		want string
	}{
		{"{{ip}}", "10.1.2.3"},
		{"abc@gmail.com/{{ip}}", "abc@gmail.com/10.1.2.3"},
		{"{{hostname}}-{{serialnumber}}", "node-a-SN1"},
		{"{{hostname}}/{{ip}}", "node-a/10.1.2.3"},
		{"  {{ip}}  ", "10.1.2.3"},
	}
	for _, tt := range tests {
		got, err := renderPath(tt.tmpl, name, true)
		if err != nil || got != tt.want {
			t.Errorf("renderPath(%q) = %q, %v; want %q", tt.tmpl, got, err, tt.want)
		}
	}
}

// A placeholder that the template does not use does not need its value.
func TestRenderPathIgnoresUnusedPlaceholders(t *testing.T) {
	got, err := renderPath("tenant/{{ip}}", pathName{IP: "10.1.2.3"}, true)
	if err != nil || got != "tenant/10.1.2.3" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// hostname and serialnumber come from the HTTP query. They are one path
// segment each: a value that could leave the tenant folder is refused.
func TestRenderPathRejectsTraversalInValues(t *testing.T) {
	attacks := []string{
		"../other-tenant/10.1.2.3",
		"..",
		".",
		"a/b",
		"a\\b",
		"x..y",
		"..%2f",
		"a b",
		"a\tb",
		"a\nb",
		"a?b",
		"a#b",
		"a{b",
		"a}b",
	}
	for _, attack := range attacks {
		for _, field := range []string{"hostname", "serialnumber"} {
			name := pathName{IP: "10.1.2.3", Hostname: "ok", SerialNumber: "ok"}
			tmpl := "abc@gmail.com/{{hostname}}"
			if field == "hostname" {
				name.Hostname = attack
			} else {
				name.SerialNumber = attack
				tmpl = "abc@gmail.com/{{serialnumber}}"
			}
			_, err := renderPath(tmpl, name, true)
			var fieldErr *fieldError
			if !errors.As(err, &fieldErr) || fieldErr.Field != field || !fieldErr.Invalid {
				t.Errorf("%s=%q: err = %v, want invalid %s", field, attack, err, field)
			}
			if err != nil && strings.Contains(err.Error(), attack) {
				t.Errorf("%s=%q: error repeats the value: %v", field, attack, err)
			}
		}
	}
}

func TestRenderPathMissingValues(t *testing.T) {
	_, err := renderPath("{{hostname}}/{{ip}}", pathName{IP: "10.1.2.3"}, true)
	var fieldErr *fieldError
	if !errors.As(err, &fieldErr) || fieldErr.Field != "hostname" || fieldErr.Invalid {
		t.Fatalf("err = %v, want missing hostname", err)
	}
	_, err = renderPath("{{serialnumber}}", pathName{IP: "10.1.2.3", SerialNumber: "  "}, true)
	if !errors.As(err, &fieldErr) || fieldErr.Field != "serialnumber" || fieldErr.Invalid {
		t.Fatalf("err = %v, want missing serialnumber", err)
	}
	_, err = renderPath("{{ip}}", pathName{IP: "not-an-ip"}, true)
	if !errors.As(err, &fieldErr) || fieldErr.Field != "ip" || !fieldErr.Invalid {
		t.Fatalf("err = %v, want invalid ip", err)
	}
}

func TestDefaultPathDerivation(t *testing.T) {
	d := pathName{IP: "default", Hostname: "default", SerialNumber: "default"}
	tests := map[string]string{
		"{{ip}}":                        "default",
		"pdu-{{ip}}":                    "pdu-default",
		"abc@gmail.com/{{ip}}":          "abc@gmail.com/default",
		"{{hostname}}-{{serialnumber}}": "default-default",
	}
	for tmpl, want := range tests {
		got, err := renderPath(tmpl, d, false)
		if err != nil || got != want {
			t.Errorf("default of %q = %q, %v; want %q", tmpl, got, err, want)
		}
	}
}

func TestNormalizeMount(t *testing.T) {
	good := map[string]string{
		"snmp":          "snmp",
		"/snmp/":        "snmp",
		"tenants/abc":   "tenants/abc",
		"tenants/abc/":  "tenants/abc",
		"  snmp  ":      "snmp",
		"test/bmccreds": "test/bmccreds",
	}
	for in, want := range good {
		got, err := normalizeMount(in)
		if err != nil || got != want {
			t.Errorf("normalizeMount(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "  ", "/", "a//b", "a/../b", "..", "a b", "a?b", "a\\b", "a{b"} {
		if _, err := normalizeMount(bad); err == nil {
			t.Errorf("normalizeMount(%q) accepted", bad)
		}
	}
}
