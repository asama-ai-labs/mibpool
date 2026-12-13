// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package targets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuthForOverrideAndDefault(t *testing.T) {
	m, err := NewMap(Config{
		DefaultAuth: "v2c",
		Targets: map[string]Target{
			"192.0.2.207":     {Auth: "v2c"},
			"192.0.2.208:161": {Auth: "v3"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		target string
		auth   string
	}{
		{target: "192.0.2.206", auth: "v2c"},
		{target: "192.0.2.207", auth: "v2c"},
		{target: "tcp://192.0.2.208:161", auth: "v3"},
	}

	for _, tc := range tests {
		auth, err := m.AuthFor(tc.target)
		if err != nil || auth != tc.auth {
			t.Fatalf("AuthFor(%q) = (%q, %v), want %q", tc.target, auth, err, tc.auth)
		}
	}
}

func TestLoadFileAuths(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "targets.yaml")
	body := []byte(`
default_auth: v2c
auths:
  v2c:
    community: secret-community
    version: 2
  v3:
    username: snmpuser
    security_level: noAuthNoPriv
    version: 3
targets:
  10.1.1.1:
    auth: v3
`)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := loaded.Map.AuthFor("10.1.1.1")
	if err != nil || auth != "v3" {
		t.Fatalf("AuthFor = (%q, %v)", auth, err)
	}
	v2c := loaded.Auths["v2c"]
	if v2c == nil || string(v2c.Community) != "secret-community" || v2c.Version != 2 {
		t.Fatalf("v2c = %+v", v2c)
	}
	v3 := loaded.Auths["v3"]
	if v3 == nil || v3.Username != "snmpuser" || v3.Version != 3 {
		t.Fatalf("v3 = %+v", v3)
	}
}

func TestLoadFileRejectsUnknownAuthRef(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "targets.yaml")
	body := []byte(`
default_auth: missing
auths:
  v2c:
    community: secret-community
    version: 2
targets:
  10.1.1.1:
    auth: other
`)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadFile(path)
	if err == nil {
		t.Fatal("expected error for auth names missing from auths")
	}
	if !strings.Contains(err.Error(), `default_auth "missing"`) {
		t.Fatalf("error = %v", err)
	}

	body = []byte(`
default_auth: v2c
auths:
  v2c:
    community: secret-community
    version: 2
targets:
  10.1.1.1:
    auth: other
`)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = LoadFile(path)
	if err == nil || !strings.Contains(err.Error(), `auth "other" is not defined`) {
		t.Fatalf("error = %v", err)
	}
}

func TestLoadFileAllowsNamesWhenAuthsEmpty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "targets.yaml")
	body := []byte(`
default_auth: v2c
targets:
  10.1.1.1:
    auth: v3
`)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := loaded.Map.AuthFor("10.1.1.1")
	if err != nil || auth != "v3" {
		t.Fatalf("AuthFor = (%q, %v)", auth, err)
	}
}

func TestAuthForMissingMapping(t *testing.T) {
	m, err := NewMap(Config{
		Targets: map[string]Target{
			"10.0.0.1": {Auth: "v2c"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.AuthFor("10.0.0.2"); err == nil {
		t.Fatal("expected error for unmapped target without default")
	}
}
