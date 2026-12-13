// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package targets

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/snmp_exporter/config"
	"go.yaml.in/yaml/v2"

	"github.com/asama-ai-labs/mibpool/internal/credentials"
	"github.com/asama-ai-labs/mibpool/internal/credentials/onepassword"
)

func TestResolvePrecedence(t *testing.T) {
	defaults, err := credentials.Resolve(credentials.Raw{}, credentials.Overrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if defaults.Name != credentials.NameYAML || defaults.Timeout != 5*time.Second {
		t.Fatalf("defaults = %+v", defaults)
	}
	settings := opSettings(t, defaults)
	if settings.ItemTemplate != "{{ip}}" || settings.Vault != "" {
		t.Fatalf("onepassword defaults = %+v", settings)
	}
	if settings.Fields != (onepassword.Fields{Username: "username", Password: "password", PrivPassword: "priv_password", Community: "community"}) {
		t.Fatalf("fields = %+v", settings.Fields)
	}

	file := rawCreds(t, `
credentials:
  provider: yaml
  timeout: 2s
  onepassword:
    vault: from-yaml
    item_template: "yaml-{{ip}}"
    fields:
      community: yaml_community
`)
	merged, err := credentials.Resolve(file, credentials.Overrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	settings = opSettings(t, merged)
	if merged.Name != credentials.NameYAML || merged.Timeout != 2*time.Second || settings.Vault != "from-yaml" {
		t.Fatalf("yaml merge = %+v %+v", merged, settings)
	}
	if settings.ItemTemplate != "yaml-{{ip}}" || settings.Fields.Community != "yaml_community" {
		t.Fatalf("yaml fields = %+v", settings)
	}
	if settings.Fields.Username != "username" || settings.Fields.Password != "password" {
		t.Fatalf("missing yaml fields did not keep defaults: %+v", settings.Fields)
	}

	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "ops-token")
	cli, err := credentials.Resolve(file, credentials.Overrides{
		Provider: credentials.NameOnePassword,
		Timeout:  9 * time.Second,
		Blocks: map[string]map[string]string{
			credentials.NameOnePassword: {
				"vault": "from-cli", "item_template": "cli-{{ip}}",
				"username": "cli_user", "password": "cli_pass",
				"priv_password": "cli_priv", "community": "cli_comm",
			},
		},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	settings = opSettings(t, cli)
	if cli.Name != credentials.NameOnePassword || cli.Timeout != 9*time.Second || settings.Vault != "from-cli" {
		t.Fatalf("cli merge = %+v %+v", cli, settings)
	}
	if settings.ItemTemplate != "cli-{{ip}}" || settings.Fields.Username != "cli_user" || settings.Fields.Community != "cli_comm" {
		t.Fatalf("cli fields = %+v", settings.Fields)
	}

	backRaw := rawCreds(t, `
credentials:
  provider: onepassword
  onepassword:
    vault: vault
`)
	back, err := credentials.Resolve(backRaw, credentials.Overrides{Provider: "YAML"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	settings = opSettings(t, back)
	if back.Name != credentials.NameYAML || settings.Vault != "vault" {
		t.Fatalf("explicit yaml override = %+v %+v", back, settings)
	}
}

func TestTimeoutRequiresUnit(t *testing.T) {
	bare := rawCreds(t, "credentials:\n  timeout: 5\n")
	if _, err := credentials.Resolve(bare, credentials.Overrides{}, nil); err == nil {
		t.Fatal("unitless timeout was accepted")
	}
	withUnit := rawCreds(t, "credentials:\n  timeout: 5s\n")
	sel, err := credentials.Resolve(withUnit, credentials.Overrides{}, nil)
	if err != nil || sel.Timeout != 5*time.Second {
		t.Fatalf("timeout = %s err %v", sel.Timeout, err)
	}
}

func TestOnePasswordFieldLabel(t *testing.T) {
	file := rawCreds(t, `
credentials:
  onepassword:
    fields:
      community:
        onepassword: snmp_community
      username: login
`)
	merged, err := credentials.Resolve(file, credentials.Overrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	settings := opSettings(t, merged)
	if settings.Fields.Community != "snmp_community" || settings.Fields.Username != "login" {
		t.Fatalf("fields = %+v", settings.Fields)
	}
	if settings.Fields.Password != "password" {
		t.Fatalf("unset field changed: %+v", settings.Fields)
	}
	var bad struct {
		Credentials credentials.Raw `yaml:"credentials"`
	}
	err = yaml.Unmarshal([]byte(`
credentials:
  onepassword:
    fields:
      community:
        label: snmp_community
`), &bad)
	if err == nil {
		t.Fatal("expected unknown field key to fail")
	}
}

func TestFinalizeOnePassword(t *testing.T) {
	auths := map[string]*config.Auth{
		"v3": {
			Version:       3,
			SecurityLevel: "authPriv",
			AuthProtocol:  "SHA",
			PrivProtocol:  "AES",
		},
	}
	file := rawCreds(t, `
credentials:
  provider: onepassword
  onepassword:
    vault: snmp
    item_template: "{{ip}}"
`)
	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "")
	missing, err := credentials.Resolve(file, credentials.Overrides{}, auths)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := credentials.Open(context.Background(), missing, credentials.Deps{}); err == nil || !strings.Contains(err.Error(), "OP_SERVICE_ACCOUNT_TOKEN") {
		t.Fatalf("missing token: %v", err)
	}
	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "ops-token")
	got, err := credentials.Resolve(file, credentials.Overrides{
		Blocks: map[string]map[string]string{
			credentials.NameOnePassword: {"community": "comm"},
		},
	}, auths)
	if err != nil {
		t.Fatal(err)
	}
	settings := opSettings(t, got)
	if settings.Fields.Community != "comm" || settings.Fields.Username != "username" {
		t.Fatalf("fields = %+v", settings.Fields)
	}
	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "   ")
	blank, err := credentials.Resolve(file, credentials.Overrides{}, auths)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := credentials.Open(context.Background(), blank, credentials.Deps{}); err == nil || !strings.Contains(err.Error(), "OP_SERVICE_ACCOUNT_TOKEN") {
		t.Fatalf("whitespace token: %v", err)
	}
	if _, err := credentials.Resolve(rawCreds(t, "credentials:\n  provider: vault\n"), credentials.Overrides{}, nil); err == nil {
		t.Fatal("unknown provider should be rejected")
	}
	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "ops-token")
	if _, err := credentials.Resolve(file, credentials.Overrides{
		Blocks: map[string]map[string]string{
			credentials.NameOnePassword: {"item_template": "{{host}}"},
		},
	}, auths); err == nil {
		t.Fatal("bad template should be rejected")
	}
	if _, err := credentials.Resolve(rawCreds(t, "credentials:\n  provider: onepassword\n"), credentials.Overrides{}, auths); err == nil {
		t.Fatal("missing vault should be rejected")
	}
	if _, err := credentials.Resolve(rawCreds(t, "credentials:\n  timeout: -1\n"), credentials.Overrides{}, nil); err == nil {
		t.Fatal("negative timeout should be rejected")
	}
}

func TestYAMLProviderRequiresV3Secrets(t *testing.T) {
	cases := []struct {
		name string
		auth *config.Auth
		want string
	}{
		{
			name: "noAuthNoPriv",
			auth: &config.Auth{Version: 3, SecurityLevel: "noAuthNoPriv"},
			want: "username is missing",
		},
		{
			name: "authNoPriv",
			auth: &config.Auth{Version: 3, SecurityLevel: "authNoPriv", Username: "user"},
			want: "auth password is missing",
		},
		{
			name: "authPriv",
			auth: &config.Auth{Version: 3, SecurityLevel: "authPriv", Username: "user", Password: "pass"},
			want: "priv password is missing",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := credentials.Resolve(credentials.Raw{}, credentials.Overrides{}, map[string]*config.Auth{"v3": tc.auth})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v", err)
			}
			t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "ops-token")
			_, err = credentials.Resolve(rawCreds(t, `
credentials:
  provider: onepassword
  onepassword:
    vault: snmp
`), credentials.Overrides{}, map[string]*config.Auth{"v3": tc.auth})
			if err != nil {
				t.Fatalf("onepassword rejected a credential-free profile: %v", err)
			}
		})
	}
}

func TestLoadFileRejectsTokenAndKeepsCredentialFreeProfile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "targets.yaml")
	token := "super-secret-token-value"
	body := []byte(`
credentials:
  provider: onepassword
  onepassword:
    vault: snmp
    token: ` + token + `
auths:
  v3:
    version: 3
    security_level: authPriv
    auth_protocol: SHA
    priv_protocol: AES
`)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadFile(path)
	if err == nil {
		t.Fatal("expected token field to be rejected")
	}
	if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "op://") {
		t.Fatalf("error leaked token: %v", err)
	}

	body = []byte(`
credentials:
  provider: onepassword
  timeout: 9s
  onepassword:
    vault: snmp
    item_template: "pdu-{{ip}}"
    fields:
      community: snmp_community
auths:
  v2:
    version: 2
  v3:
    version: 3
    security_level: authPriv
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
	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "ops-token")
	resolved, err := credentials.Resolve(loaded.Credentials, credentials.Overrides{
		Blocks: map[string]map[string]string{
			credentials.NameOnePassword: {"vault": "cli-vault"},
		},
	}, loaded.Auths)
	if err != nil {
		t.Fatal(err)
	}
	settings := opSettings(t, resolved)
	if resolved.Name != credentials.NameOnePassword || resolved.Timeout != 9*time.Second || settings.Vault != "cli-vault" {
		t.Fatalf("resolved = %+v %+v", resolved, settings)
	}
	if settings.ItemTemplate != "pdu-{{ip}}" || settings.Fields.Community != "snmp_community" {
		t.Fatalf("template/fields = %+v", settings)
	}
	v3 := loaded.Auths["v3"]
	if v3.Username != "" || v3.Password != "" || v3.PrivPassword != "" || v3.SecurityLevel != "authPriv" || v3.Version != 3 {
		t.Fatalf("credential-free profile = %+v", v3)
	}
	if _, err := credentials.Resolve(loaded.Credentials, credentials.Overrides{Provider: credentials.NameYAML}, loaded.Auths); err == nil {
		t.Fatal("yaml provider should still require secrets")
	}
}

func TestLoadFileRejectsBadAuthShape(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "targets.yaml")
	body := []byte(`
auths:
  v3:
    version: 3
    security_level: authPriv
    auth_protocol: NOPE
    priv_protocol: AES
    username: user
    password: pass
    priv_password: priv
`)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(path); err == nil || !strings.Contains(err.Error(), "auth protocol") {
		t.Fatalf("error = %v", err)
	}
}

func opSettings(t *testing.T, sel credentials.Selection) *onepassword.Settings {
	t.Helper()
	settings, ok := sel.Settings(credentials.NameOnePassword).(*onepassword.Settings)
	if !ok {
		t.Fatalf("settings = %#v", sel.Settings(credentials.NameOnePassword))
	}
	return settings
}

func rawCreds(t *testing.T, body string) credentials.Raw {
	t.Helper()
	var wrap struct {
		Credentials credentials.Raw `yaml:"credentials"`
	}
	if err := yaml.Unmarshal([]byte(body), &wrap); err != nil {
		t.Fatal(err)
	}
	return wrap.Credentials
}
