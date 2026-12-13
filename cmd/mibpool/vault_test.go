// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"log/slog"

	"github.com/prometheus/snmp_exporter/config"

	"github.com/asama-ai-labs/mibpool/internal/credentials"
)

// vaultFake is a minimal Vault for the handler tests. It answers the lookups
// mibpool makes: lookup-self, the KV mount check, and KV v2 reads.
type vaultFake struct {
	*httptest.Server
	mu       sync.Mutex
	secrets  map[string]string // path under snmp/data/ -> JSON of the data
	override map[string]int    // path -> status to answer with
	reads    []string
}

func newVaultFake(t *testing.T) *vaultFake {
	t.Helper()
	vf := &vaultFake{secrets: map[string]string{}, override: map[string]int{}}
	vf.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := strings.TrimPrefix(r.URL.Path, "/v1/")
		switch {
		case path == "auth/token/lookup-self":
			_, _ = w.Write([]byte(`{"data":{"ttl":2764800,"renewable":true,"policies":["default","mibpool"]}}`))
		case path == "sys/internal/ui/mounts/snmp":
			_, _ = w.Write([]byte(`{"data":{"type":"kv","options":{"version":"2"}}}`))
		case strings.HasPrefix(path, "snmp/data/"):
			key := strings.TrimPrefix(path, "snmp/data/")
			vf.mu.Lock()
			vf.reads = append(vf.reads, key)
			status, forced := vf.override[key]
			data, ok := vf.secrets[key]
			vf.mu.Unlock()
			switch {
			case forced && status == http.StatusServiceUnavailable:
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"errors":["Vault is sealed"]}`))
			case forced:
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"errors":["permission denied"]}`))
			case !ok:
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"errors":[]}`))
			default:
				_, _ = w.Write([]byte(`{"data":{"data":` + data + `,"metadata":{"version":1}}}`))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(vf.Close)
	return vf
}

func (vf *vaultFake) readCount() int {
	vf.mu.Lock()
	defer vf.mu.Unlock()
	return len(vf.reads)
}

// vaultServer wires config -> real Vault SDK -> handler, with a capturing
// resolver in place of SNMP discovery.
func vaultServer(t *testing.T, vf *vaultFake, template string, base *config.Auth) (*server, *captureResolver, *bytes.Buffer) {
	t.Helper()
	for _, name := range []string{"VAULT_ADDR", "VAULT_MOUNT_PATH", "VAULT_NAMESPACE", "VAULT_CACERT", "VAULT_SKIP_VERIFY"} {
		t.Setenv(name, "")
	}
	t.Setenv("VAULT_ADDR", vf.URL)
	t.Setenv("VAULT_TOKEN", "hvs.HANDLER-TEST-TOKEN")
	cli := credentials.Overrides{
		Provider: credentials.NameHashicorp,
		Blocks: map[string]map[string]string{credentials.NameHashicorp: {
			"mount": "snmp", "path_template": template,
		}},
	}
	sel, err := credentials.Resolve(credentials.Raw{}, cli, nil)
	if err != nil {
		t.Fatal(err)
	}
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))
	provider, err := credentials.Open(context.Background(), sel, credentials.Deps{Logger: logger})
	if err != nil {
		t.Fatal(err)
	}
	capture := &captureResolver{}
	return &server{
		logger:      logger,
		sc:          &SafeConfig{C: &config.Config{Auths: map[string]*config.Auth{"p": base}}},
		resolver:    capture,
		credentials: provider,
	}, capture, &logBuf
}

func get(srv *server, query string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	srv.handleSNMP(rr, httptest.NewRequest(http.MethodGet, "/snmp?module=telemetry&auth=p&"+query, nil))
	return rr
}

func TestHandleSNMPWithVaultSecrets(t *testing.T) {
	vf := newVaultFake(t)
	vf.secrets["tenant@example.com/10.1.2.3"] = `{"username":"abc","password":"abc-auth","priv_password":"abc-priv"}`
	base := &config.Auth{Version: 3, SecurityLevel: "authPriv", AuthProtocol: "SHA", PrivProtocol: "AES"}
	srv, capture, _ := vaultServer(t, vf, "tenant@example.com/{{ip}}", base)

	get(srv, "target=10.1.2.3")
	if !capture.called {
		t.Fatal("discovery did not run")
	}
	got := capture.auth
	if got.Username != "abc" || string(got.Password) != "abc-auth" || string(got.PrivPassword) != "abc-priv" || got.SecurityLevel != "authPriv" {
		t.Fatalf("auth passed to discovery = %+v", got)
	}
	if capture.ptr == base || base.Username != "" || base.Password != "" {
		t.Fatal("the shared profile was used or changed")
	}
}

func TestHandleSNMPVaultFailureClasses(t *testing.T) {
	const tenant = "tenant@example.com/"
	base := &config.Auth{Version: 2}
	tests := []struct {
		name       string
		setup      func(*vaultFake)
		query      string
		template   string
		wantStatus int
		wantLog    string
	}{
		{"missing secret", func(*vaultFake) {}, "target=10.1.2.3", tenant + "{{ip}}", http.StatusBadRequest, "secret not found"},
		{"missing key", func(vf *vaultFake) { vf.secrets[tenant+"10.1.2.3"] = `{"username":"u"}` }, "target=10.1.2.3", tenant + "{{ip}}", http.StatusBadRequest, "missing a required key"},
		{"unusable value", func(vf *vaultFake) { vf.secrets[tenant+"10.1.2.3"] = `{"community":true}` }, "target=10.1.2.3", tenant + "{{ip}}", http.StatusBadRequest, "unusable value"},
		{"sealed", func(vf *vaultFake) { vf.override[tenant+"10.1.2.3"] = http.StatusServiceUnavailable }, "target=10.1.2.3", tenant + "{{ip}}", http.StatusServiceUnavailable, "unavailable"},
		{"denied", func(vf *vaultFake) { vf.override[tenant+"10.1.2.3"] = http.StatusForbidden }, "target=10.1.2.3", tenant + "{{ip}}", http.StatusServiceUnavailable, "denied the request"},
		{"not an IP", func(*vaultFake) {}, "target=bmc.example.com", tenant + "{{ip}}", http.StatusBadRequest, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vf := newVaultFake(t)
			tt.setup(vf)
			srv, capture, logs := vaultServer(t, vf, tt.template, base)
			rr := get(srv, tt.query)
			if rr.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", rr.Code, tt.wantStatus, rr.Body.String())
			}
			if capture.called {
				t.Fatal("discovery ran after a credential failure")
			}
			if !strings.Contains(logs.String(), tt.wantLog) {
				t.Fatalf("log = %s, want containing %q", logs.String(), tt.wantLog)
			}
			for _, secret := range []string{"hvs.HANDLER-TEST-TOKEN", vf.URL, "permission denied", "Vault is sealed"} {
				if strings.Contains(rr.Body.String(), secret) {
					t.Fatalf("response body leaks %q: %s", secret, rr.Body.String())
				}
			}
			if strings.Contains(logs.String(), "hvs.HANDLER-TEST-TOKEN") {
				t.Fatal("the token was logged")
			}
		})
	}
}

// A hostname or serial number that tries to leave the tenant folder never
// reaches Vault.
func TestHandleSNMPRejectsPathTraversal(t *testing.T) {
	vf := newVaultFake(t)
	vf.secrets["other-tenant/10.1.2.3"] = `{"community":"stolen"}`
	vf.secrets["abc/10.1.2.3"] = `{"community":"own"}`
	srv, capture, _ := vaultServer(t, vf, "abc/{{hostname}}", &config.Auth{Version: 2})
	startReads := vf.readCount() // the startup checks do not read secrets

	for _, host := range []string{"../other-tenant/10.1.2.3", "..", "a/b", "x..y", "a%2Fb"} {
		rr := get(srv, "target=10.1.2.3&hostname="+host)
		if rr.Code != http.StatusBadRequest {
			t.Errorf("hostname=%q: status %d", host, rr.Code)
		}
		if strings.Contains(rr.Body.String(), host) {
			t.Errorf("hostname=%q is echoed back: %s", host, rr.Body.String())
		}
	}
	if capture.called || vf.readCount() != startReads {
		t.Fatalf("traversal reached discovery (%v) or Vault (%d reads)", capture.called, vf.readCount()-startReads)
	}
}

func TestHandleSNMPServesAnOldSecretDuringAnOutage(t *testing.T) {
	vf := newVaultFake(t)
	vf.secrets["10.1.2.3"] = `{"community":"public-lab"}`
	srv, capture, _ := vaultServer(t, vf, "{{ip}}", &config.Auth{Version: 2})

	get(srv, "target=10.1.2.3")
	if !capture.called || string(capture.auth.Community) != "public-lab" {
		t.Fatalf("first scrape: called=%v auth=%+v", capture.called, capture.auth)
	}
	// Vault goes down. The copy is still within its 5 minutes, so nothing is
	// read at all and the scrape works.
	vf.mu.Lock()
	vf.override["10.1.2.3"] = http.StatusServiceUnavailable
	vf.mu.Unlock()
	capture.called = false
	before := vf.readCount()
	get(srv, "target=10.1.2.3")
	if !capture.called || string(capture.auth.Community) != "public-lab" || vf.readCount() != before {
		t.Fatalf("cached scrape: called=%v reads=%d", capture.called, vf.readCount()-before)
	}
}
