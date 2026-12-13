// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdk "github.com/1password/onepassword-sdk-go"
	"github.com/alecthomas/kingpin/v2"
	"github.com/prometheus/snmp_exporter/config"

	"github.com/asama-ai-labs/mibpool/internal/credentials"
	"github.com/asama-ai-labs/mibpool/internal/credentials/onepassword"
	"github.com/asama-ai-labs/mibpool/internal/discover"
)

type captureResolver struct {
	ptr    *config.Auth
	auth   config.Auth
	called bool
}

func (c *captureResolver) Resolve(_ context.Context, _, _ string, auth *config.Auth, _ string) (discover.Result, error) {
	c.called = true
	c.ptr = auth
	if auth != nil {
		c.auth = *auth
	}
	return discover.Result{}, errors.New("stop-after-auth")
}

type fakeSecrets struct {
	refs []string
	err  error
	miss bool
}

func (f *fakeSecrets) ResolveAll(_ context.Context, refs []string) (sdk.ResolveAllResponse, error) {
	f.refs = append([]string(nil), refs...)
	if f.err != nil {
		return sdk.ResolveAllResponse{}, f.err
	}
	out := sdk.ResolveAllResponse{
		IndividualResponses: map[string]sdk.Response[sdk.ResolvedReference, sdk.ResolveReferenceError]{},
	}
	for _, ref := range refs {
		if f.miss {
			out.IndividualResponses[ref] = sdk.Response[sdk.ResolvedReference, sdk.ResolveReferenceError]{
				Error: &sdk.ResolveReferenceError{Type: sdk.ResolveReferenceErrorTypeVariantItemNotFound},
			}
			continue
		}
		secret := "op-" + ref[strings.LastIndex(ref, "/")+1:]
		out.IndividualResponses[ref] = sdk.Response[sdk.ResolvedReference, sdk.ResolveReferenceError]{
			Content: &sdk.ResolvedReference{Secret: secret},
		}
	}
	return out, nil
}

func TestHandleSNMPAuthOverlay(t *testing.T) {
	cases := []struct {
		name    string
		version int
		level   string
		target  string
		want    func(config.Auth) bool
		refs    int
	}{
		{
			name: "v1 community", version: 1, target: "10.2.2.2:161", refs: 1,
			want: func(a config.Auth) bool {
				return a.Community == "op-community" && a.Username == "" && a.Password == "" && a.PrivPassword == ""
			},
		},
		{
			name: "v2 community", version: 2, target: "tcp://10.2.2.3:161", refs: 1,
			want: func(a config.Auth) bool { return a.Community == "op-community" && a.Username == "" },
		},
		{
			name: "v3 noAuthNoPriv", version: 3, level: "noAuthNoPriv", target: "10.2.2.4", refs: 1,
			want: func(a config.Auth) bool {
				return a.Username == "op-username" && a.Password == "" && a.PrivPassword == "" && a.Community == ""
			},
		},
		{
			name: "v3 authNoPriv", version: 3, level: "authNoPriv", target: "10.2.2.5", refs: 2,
			want: func(a config.Auth) bool {
				return a.Username == "op-username" && a.Password == "op-password" && a.PrivPassword == ""
			},
		},
		{
			name: "v3 authPriv", version: 3, level: "authPriv", target: "[2001:db8::8]:161", refs: 3,
			want: func(a config.Auth) bool {
				return a.Username == "op-username" && a.Password == "op-password" && a.PrivPassword == "op-priv_password" && a.AuthProtocol == "SHA" && a.PrivProtocol == "AES"
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := &config.Auth{
				Community:     "yaml-community",
				Username:      "yaml-user",
				Password:      "yaml-password",
				PrivPassword:  "yaml-priv",
				SecurityLevel: tc.level,
				AuthProtocol:  "SHA",
				PrivProtocol:  "AES",
				Version:       tc.version,
			}
			if tc.level == "" {
				base.SecurityLevel = "noAuthNoPriv"
			}
			secrets := &fakeSecrets{}
			provider, err := onepassword.New(secrets, onepassword.Settings{
				Vault:        "snmp",
				ItemTemplate: "{{ip}}",
				Timeout:      time.Second,
				Fields: onepassword.Fields{
					Username: "username", Password: "password", PrivPassword: "priv_password", Community: "community",
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			capture := &captureResolver{}
			srv := &server{
				logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
				sc:          &SafeConfig{C: &config.Config{Auths: map[string]*config.Auth{"profile": base}}},
				resolver:    capture,
				credentials: provider,
			}
			rr := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/snmp", nil)
			q := req.URL.Query()
			q.Set("target", tc.target)
			q.Set("module", "telemetry")
			q.Set("auth", "profile")
			req.URL.RawQuery = q.Encode()
			srv.handleSNMP(rr, req)
			if !capture.called {
				t.Fatalf("status %d body %s", rr.Code, rr.Body.String())
			}
			if capture.ptr == base {
				t.Fatal("handler passed the shared auth profile")
			}
			if !tc.want(capture.auth) {
				t.Fatalf("auth passed to discovery = %+v", capture.auth)
			}
			if len(secrets.refs) != tc.refs {
				t.Fatalf("refs = %#v", secrets.refs)
			}
			if string(base.Community) != "yaml-community" || base.Username != "yaml-user" || string(base.Password) != "yaml-password" {
				t.Fatalf("shared profile mutated: %+v", base)
			}
			body := rr.Body.String()
			for _, leak := range []string{"yaml-community", "yaml-password", "yaml-priv", "op-community", "op-password", "op://"} {
				if strings.Contains(body, leak) {
					t.Fatalf("body leaked %q: %s", leak, body)
				}
			}
		})
	}
}

func TestHandleSNMPFailClosedNoYAMLFallback(t *testing.T) {
	base := &config.Auth{Version: 2, Community: "yaml-community", SecurityLevel: "noAuthNoPriv"}
	secrets := &fakeSecrets{err: errors.New("sdk down op://snmp/10.9.9.9/community hunter2")}
	provider, err := onepassword.New(secrets, onepassword.Settings{
		Vault: "snmp", ItemTemplate: "{{ip}}", Timeout: time.Second,
		Fields: onepassword.Fields{Community: "community", Username: "username", Password: "password", PrivPassword: "priv_password"},
	})
	if err != nil {
		t.Fatal(err)
	}
	capture := &captureResolver{}
	srv := &server{
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		sc:          &SafeConfig{C: &config.Config{Auths: map[string]*config.Auth{"v2c": base}}},
		resolver:    capture,
		credentials: provider,
	}
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/snmp?target=10.9.9.9&module=telemetry&auth=v2c", nil)
	srv.handleSNMP(rr, req)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body %s", rr.Code, rr.Body.String())
	}
	if capture.called {
		t.Fatal("discovery ran after credential failure")
	}
	body := rr.Body.String()
	if strings.Contains(body, "yaml-community") || strings.Contains(body, "hunter2") || strings.Contains(body, "op://") {
		t.Fatalf("body = %s", body)
	}
	if string(base.Community) != "yaml-community" {
		t.Fatal("shared profile changed")
	}

	secrets.err = nil
	secrets.miss = true
	rr = httptest.NewRecorder()
	srv.handleSNMP(rr, httptest.NewRequest(http.MethodGet, "/snmp?target=example.com&module=telemetry&auth=v2c", nil))
	if rr.Code != http.StatusBadRequest || capture.called {
		t.Fatalf("dns target status %d called %v body %s", rr.Code, capture.called, rr.Body.String())
	}
	if string(base.Community) != "yaml-community" {
		t.Fatal("shared profile changed after bad target")
	}
}

func TestHandleSNMPYAMLProviderKeepsSharedProfile(t *testing.T) {
	base := &config.Auth{Version: 2, Community: "public"}
	capture := &captureResolver{}
	srv := &server{
		logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		sc:       &SafeConfig{C: &config.Config{Auths: map[string]*config.Auth{"v2c": base}}},
		resolver: capture,
	}
	rr := httptest.NewRecorder()
	srv.handleSNMP(rr, httptest.NewRequest(http.MethodGet, "/snmp?target=10.0.0.8&module=telemetry&auth=v2c", nil))
	if !capture.called || capture.ptr != base {
		t.Fatalf("called=%v ptr=%p base=%p", capture.called, capture.ptr, base)
	}
	if string(capture.auth.Community) != "public" {
		t.Fatalf("community = %q", capture.auth.Community)
	}
}

func TestConnectCredentialsRedactsToken(t *testing.T) {
	token := "ops_super_secret_token"
	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", token)
	sel, err := credentials.Resolve(credentials.Raw{}, credentials.Overrides{
		Provider: credentials.NameOnePassword,
		Blocks: map[string]map[string]string{
			credentials.NameOnePassword: {"vault": "snmp"},
		},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = credentials.Open(context.Background(), sel, credentials.Deps{
		Hook: onepassword.DialFunc(func(context.Context, string) (onepassword.SecretClient, error) {
			return nil, errors.New("rejected " + token + " op://snmp/10.0.0.1/password")
		}),
	})
	if err == nil {
		t.Fatal("expected init failure")
	}
	if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "op://") {
		t.Fatalf("init error leaked secrets: %v", err)
	}
	yamlSel, err := credentials.Resolve(credentials.Raw{}, credentials.Overrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := credentials.Open(context.Background(), yamlSel, credentials.Deps{})
	if err != nil || provider == nil {
		t.Fatalf("yaml provider = (%v, %v)", provider, err)
	}
}

func TestNoCredentialTokenFlag(t *testing.T) {
	model := kingpin.CommandLine.Model()
	for _, fl := range model.Flags {
		name := strings.ToLower(fl.Name + " " + fl.Envar)
		if strings.Contains(name, "token") || strings.Contains(name, "secret") {
			t.Fatalf("flag %q can carry a credential", fl.Name)
		}
	}
}

// fakeLoggable stands in for any provider's failure type.
type fakeLoggable struct{}

func (fakeLoggable) Error() string { return "lookup failed" }
func (fakeLoggable) LogRecord() (string, []any) {
	return "example backend item not found", []any{"mount", "snmp", "path", "10.0.0.1"}
}

func TestLogCredentialFailureIsProviderNeutral(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))

	logCredentialFailure(logger, &onepassword.Error{Kind: onepassword.KindNotFound, Vault: "snmp", Item: "10.0.0.1"})
	for _, want := range []string{"1Password item not found in vault", "vault=snmp", "item=10.0.0.1"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("1Password log %q missing %q", buf.String(), want)
		}
	}

	buf.Reset()
	logCredentialFailure(logger, fakeLoggable{})
	for _, want := range []string{"example backend item not found", "mount=snmp", "path=10.0.0.1"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("generic log %q missing %q", buf.String(), want)
		}
	}

	buf.Reset()
	logCredentialFailure(logger, errors.New("boom"))
	if !strings.Contains(buf.String(), "credential lookup failed") {
		t.Fatalf("plain error log = %q", buf.String())
	}
}
