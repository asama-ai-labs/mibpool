// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package hashicorp

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	kingpin "github.com/alecthomas/kingpin/v2"
	"github.com/prometheus/snmp_exporter/config"
	"go.yaml.in/yaml/v2"

	"github.com/asama-ai-labs/mibpool/internal/credentials"
)

func parseRaw(body string) (credentials.Raw, error) {
	var wrap struct {
		Credentials credentials.Raw `yaml:"credentials"`
	}
	err := yaml.Unmarshal([]byte(body), &wrap)
	return wrap.Credentials, err
}

func mustRaw(t *testing.T, body string) credentials.Raw {
	t.Helper()
	raw, err := parseRaw(body)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func resolve(t *testing.T, raw credentials.Raw, cli credentials.Overrides) (credentials.Selection, error) {
	t.Helper()
	if cli.Provider == "" {
		cli.Provider = credentials.NameHashicorp
	}
	return credentials.Resolve(raw, cli, nil)
}

func settingsOf(t *testing.T, sel credentials.Selection) *Settings {
	t.Helper()
	s, ok := sel.Settings(credentials.NameHashicorp).(*Settings)
	if !ok {
		t.Fatalf("settings = %#v", sel.Settings(credentials.NameHashicorp))
	}
	return s
}

func TestProviderIsRegisteredAndSelectable(t *testing.T) {
	if !credentials.Known(credentials.NameHashicorp) {
		t.Fatal("hashicorp is not registered")
	}
	clearVaultEnv(t)
	t.Setenv("VAULT_ADDR", "http://vault:8200")
	t.Setenv("VAULT_MOUNT_PATH", "snmp")
	sel, err := resolve(t, credentials.Raw{}, credentials.Overrides{})
	if err != nil || sel.Name != credentials.NameHashicorp {
		t.Fatalf("sel = %+v, %v", sel, err)
	}
}

func TestDefaultsComeFromTheEnvironment(t *testing.T) {
	clearVaultEnv(t)
	t.Setenv("VAULT_ADDR", "https://vault.example.com:8200")
	t.Setenv("VAULT_MOUNT_PATH", "tenants/abc")
	t.Setenv("VAULT_NAMESPACE", "team-a")
	t.Setenv("VAULT_CACERT", "/etc/ssl/vault-ca.pem")
	t.Setenv("VAULT_SKIP_VERIFY", "true")
	sel, err := resolve(t, credentials.Raw{}, credentials.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	s := settingsOf(t, sel)
	if s.Address != "https://vault.example.com:8200" || s.Mount != "tenants/abc" || s.Namespace != "team-a" ||
		s.CACert != "/etc/ssl/vault-ca.pem" || !s.InsecureSkipVerify {
		t.Fatalf("settings = %+v", s)
	}
	if s.KVVersion != "2" || s.PathTemplate != "{{ip}}" || s.DefaultPath != "" || s.Timeout != 5*time.Second {
		t.Fatalf("built-in defaults = %+v", s)
	}
	if s.Fields != (Fields{Username: "username", Password: "password", PrivPassword: "priv_password", Community: "community"}) {
		t.Fatalf("fields = %+v", s.Fields)
	}
}

// Precedence is built-in default, then environment, then the targets file, then flags.
func TestPrecedenceDefaultEnvYAMLFlags(t *testing.T) {
	clearVaultEnv(t)
	t.Setenv("VAULT_ADDR", "http://env:8200")
	t.Setenv("VAULT_MOUNT_PATH", "from-env")
	t.Setenv("VAULT_NAMESPACE", "from-env")

	raw := mustRaw(t, `
credentials:
  provider: hashicorp
  timeout: 2s
  hashicorp:
    mount: from-yaml
    kv_version: auto
    path_template: "yaml/{{ip}}"
    default_path: yaml/default
    fields:
      community: yaml_community
`)
	sel, err := credentials.Resolve(raw, credentials.Overrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := settingsOf(t, sel)
	if s.Address != "http://env:8200" || s.Namespace != "from-env" {
		t.Fatalf("env was lost: %+v", s)
	}
	if s.Mount != "from-yaml" || s.KVVersion != "auto" || s.PathTemplate != "yaml/{{ip}}" || s.DefaultPath != "yaml/default" || s.Timeout != 2*time.Second {
		t.Fatalf("yaml did not override env: %+v", s)
	}
	if s.Fields.Community != "yaml_community" || s.Fields.Username != "username" {
		t.Fatalf("fields = %+v (unset keys keep their defaults)", s.Fields)
	}

	app := kingpin.New("mibpool-test", "")
	flags := credentials.AddFlags(app)
	_, err = app.Parse([]string{
		"--credentials.hashicorp.address=https://cli:8200",
		"--credentials.hashicorp.mount=from-cli",
		"--credentials.hashicorp.kv-version=1",
		"--credentials.hashicorp.path-template=cli/{{ip}}",
		"--credentials.hashicorp.default-path=cli/default",
		"--credentials.hashicorp.namespace=cli-ns",
		"--credentials.hashicorp.field.community=cli_community",
		"--credentials.hashicorp.field.username=cli_user",
		"--credentials.hashicorp.field.password=cli_pass",
		"--credentials.hashicorp.field.priv-password=cli_priv",
		"--credentials.timeout=3s",
	})
	if err != nil {
		t.Fatal(err)
	}
	sel, err = credentials.Resolve(raw, flags.Overrides(), nil)
	if err != nil {
		t.Fatal(err)
	}
	s = settingsOf(t, sel)
	if s.Address != "https://cli:8200" || s.Mount != "from-cli" || s.KVVersion != "1" || s.PathTemplate != "cli/{{ip}}" ||
		s.DefaultPath != "cli/default" || s.Namespace != "cli-ns" || s.Timeout != 3*time.Second {
		t.Fatalf("flags did not win: %+v", s)
	}
	if s.Fields != (Fields{Username: "cli_user", Password: "cli_pass", PrivPassword: "cli_priv", Community: "cli_community"}) {
		t.Fatalf("flag fields = %+v", s.Fields)
	}
}

func TestTLSSettingsAreEnvOrFlagOnly(t *testing.T) {
	clearVaultEnv(t)
	t.Setenv("VAULT_ADDR", "https://vault:8200")
	t.Setenv("VAULT_MOUNT_PATH", "snmp")
	app := kingpin.New("mibpool-test", "")
	flags := credentials.AddFlags(app)
	if _, err := app.Parse([]string{"--credentials.hashicorp.ca-cert=/tmp/ca.pem", "--credentials.hashicorp.insecure-skip-verify"}); err != nil {
		t.Fatal(err)
	}
	sel, err := resolve(t, credentials.Raw{}, flags.Overrides())
	if err != nil {
		t.Fatal(err)
	}
	if s := settingsOf(t, sel); s.CACert != "/tmp/ca.pem" || !s.InsecureSkipVerify {
		t.Fatalf("flags: %+v", s)
	}

	for _, key := range []string{"ca_cert: /tmp/ca.pem", "insecure_skip_verify: true"} {
		_, err := parseRaw("credentials:\n  hashicorp:\n    " + key + "\n")
		if err == nil || !strings.Contains(err.Error(), "not accepted in the targets file") || !strings.Contains(err.Error(), "VAULT_") {
			t.Errorf("%q: err = %v", key, err)
		}
	}
}

func TestSkipVerifyEnvIsParsedStrictly(t *testing.T) {
	clearVaultEnv(t)
	t.Setenv("VAULT_ADDR", "http://vault:8200")
	t.Setenv("VAULT_MOUNT_PATH", "snmp")
	t.Setenv("VAULT_SKIP_VERIFY", "yes-please")
	_, err := resolve(t, credentials.Raw{}, credentials.Overrides{})
	if err == nil || !strings.Contains(err.Error(), "VAULT_SKIP_VERIFY") || strings.Contains(err.Error(), "yes-please") {
		t.Fatalf("err = %v", err)
	}
	t.Setenv("VAULT_SKIP_VERIFY", "false")
	sel, err := resolve(t, credentials.Raw{}, credentials.Overrides{})
	if err != nil || settingsOf(t, sel).InsecureSkipVerify {
		t.Fatalf("false must stay false: %v", err)
	}
}

func TestYAMLRejectsBadBlocks(t *testing.T) {
	tests := map[string]string{
		"unknown key":      "hashicorp:\n    mountt: x",
		"token":            "hashicorp:\n    token: abc",
		"nested token":     "hashicorp:\n    fields:\n      token: abc",
		"vault token key":  "hashicorp:\n    vault_token: abc",
		"unknown field":    "hashicorp:\n    fields:\n      pass: x",
		"field as mapping": "hashicorp:\n    fields:\n      password:\n        onepassword: p",
		"not a mapping":    "hashicorp: nope",
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			raw, err := parseRaw("credentials:\n  " + body + "\n")
			if err == nil {
				// "not a mapping" is caught when the settings are merged.
				clearVaultEnv(t)
				t.Setenv("VAULT_ADDR", "http://vault:8200")
				t.Setenv("VAULT_MOUNT_PATH", "snmp")
				_, err = resolve(t, raw, credentials.Overrides{})
			}
			if err == nil {
				t.Fatal("accepted")
			}
		})
	}
	// The error for a token names the fix and never echoes its value.
	_, err := parseRaw("credentials:\n  hashicorp:\n    token: hvs.SECRET\n")
	if err == nil || strings.Contains(err.Error(), "hvs.SECRET") || !strings.Contains(err.Error(), "VAULT_TOKEN") {
		t.Fatalf("err = %v", err)
	}
}

func TestValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		yaml string
		want string
	}{
		{"no address", map[string]string{"VAULT_MOUNT_PATH": "snmp"}, "", "credentials.hashicorp.address"},
		{"address without scheme", map[string]string{"VAULT_ADDR": "vault:8200", "VAULT_MOUNT_PATH": "snmp"}, "", "credentials.hashicorp.address"},
		{"address with password", map[string]string{"VAULT_ADDR": "https://u:pw@vault:8200", "VAULT_MOUNT_PATH": "snmp"}, "", "must not contain a user"},
		{"no mount", map[string]string{"VAULT_ADDR": "http://vault:8200"}, "", "credentials.hashicorp.mount is required"},
		{"bad mount", map[string]string{"VAULT_ADDR": "http://vault:8200", "VAULT_MOUNT_PATH": "a/../b"}, "", "credentials.hashicorp.mount is invalid"},
		{"bad kv", okEnv(), "kv_version: 3", "kv_version must be 1, 2 or auto"},
		{"bad template", okEnv(), `path_template: "../{{ip}}"`, "path_template is invalid"},
		{"unknown placeholder", okEnv(), `path_template: "{{tenant}}/{{ip}}"`, "unsupported placeholder"},
		{"placeholder in default_path", okEnv(), `default_path: "{{ip}}"`, "default_path is invalid"},
		{"empty field key", okEnv(), "fields:\n      password: \"\"", "fields.password is invalid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearVaultEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			body := "credentials:\n  provider: hashicorp\n"
			if tt.yaml != "" {
				body += "  hashicorp:\n    " + tt.yaml + "\n"
			}
			_, err := credentials.Resolve(mustRaw(t, body), credentials.Overrides{}, nil)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func okEnv() map[string]string {
	return map[string]string{"VAULT_ADDR": "http://vault:8200", "VAULT_MOUNT_PATH": "snmp"}
}

func TestKVVersionAcceptsNumberOrText(t *testing.T) {
	for _, value := range []string{"2", `"2"`, "1", "auto", "AUTO"} {
		clearVaultEnv(t)
		t.Setenv("VAULT_ADDR", "http://vault:8200")
		t.Setenv("VAULT_MOUNT_PATH", "snmp")
		raw := mustRaw(t, "credentials:\n  provider: hashicorp\n  hashicorp:\n    kv_version: "+value+"\n")
		if _, err := credentials.Resolve(raw, credentials.Overrides{}, nil); err != nil {
			t.Errorf("kv_version %s: %v", value, err)
		}
	}
}

func TestProviderFlagIsSelectable(t *testing.T) {
	app := kingpin.New("mibpool-test", "")
	credentials.AddFlags(app)
	var help bytes.Buffer
	app.UsageWriter(&help)
	app.Usage([]string{})
	if !strings.Contains(help.String(), "hashicorp") {
		t.Error("--help does not mention hashicorp")
	}
	if strings.Contains(help.String(), "Timeout for a 1Password credential lookup") {
		t.Error("--credentials.timeout help is still 1Password specific")
	}
	if _, err := app.Parse([]string{"--credentials.provider=hashicorp"}); err != nil {
		t.Fatal(err)
	}
}

// --- startup ---------------------------------------------------------------

type logs struct{ buf bytes.Buffer }

func (l *logs) logger() *slog.Logger {
	return slog.New(slog.NewTextHandler(&l.buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
}
func (l *logs) String() string { return l.buf.String() }

func openWith(t *testing.T, reader Reader, mutateEnv func(), cli credentials.Overrides, deps credentials.Deps) (credentials.Provider, *logs, error) {
	t.Helper()
	clearVaultEnv(t)
	t.Setenv("VAULT_ADDR", "https://vault.example.com:8200")
	t.Setenv("VAULT_MOUNT_PATH", "snmp")
	t.Setenv("VAULT_TOKEN", "hvs.TOP-SECRET-TOKEN")
	if mutateEnv != nil {
		mutateEnv()
	}
	sel, err := resolve(t, credentials.Raw{}, cli)
	if err != nil {
		t.Fatal(err)
	}
	l := &logs{}
	deps.Logger = l.logger()
	deps.Hook = DialFunc(func(context.Context, Settings, string) (Reader, error) { return reader, nil })
	p, err := credentials.Open(context.Background(), sel, deps)
	return p, l, err
}

func TestStartupRequiresTheToken(t *testing.T) {
	clearVaultEnv(t)
	t.Setenv("VAULT_ADDR", "http://vault:8200")
	t.Setenv("VAULT_MOUNT_PATH", "snmp")
	sel, err := resolve(t, credentials.Raw{}, credentials.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = credentials.Open(context.Background(), sel, credentials.Deps{})
	if err == nil || !strings.Contains(err.Error(), "VAULT_TOKEN is required") {
		t.Fatalf("err = %v", err)
	}
}

func TestStartupChecksTheCAFile(t *testing.T) {
	clearVaultEnv(t)
	t.Setenv("VAULT_ADDR", "https://vault:8200")
	t.Setenv("VAULT_MOUNT_PATH", "snmp")
	t.Setenv("VAULT_TOKEN", "tok")
	t.Setenv("VAULT_CACERT", filepath.Join(t.TempDir(), "missing.pem"))
	sel, err := resolve(t, credentials.Raw{}, credentials.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = credentials.Open(context.Background(), sel, credentials.Deps{})
	if err == nil || !strings.Contains(err.Error(), "CA certificate file cannot be read") {
		t.Fatalf("err = %v", err)
	}
}

func TestStartupHealthyToken(t *testing.T) {
	reader := newFake()
	reader.token = TokenInfo{TTL: 30 * 24 * time.Hour, Renewable: true, Policies: []string{"default", "mibpool"}}
	p, l, err := openWith(t, reader, nil, credentials.Overrides{}, credentials.Deps{})
	if err != nil || p == nil {
		t.Fatal(err)
	}
	out := l.String()
	if !strings.Contains(out, "token checked") || strings.Contains(out, "level=WARN") {
		t.Fatalf("log = %s", out)
	}
	if strings.Contains(out, "TOP-SECRET") {
		t.Fatalf("the token was logged: %s", out)
	}
}

func TestStartupWarnings(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*fakeReader)
		env   func()
		want  string
	}{
		{"token expires soon", func(r *fakeReader) { r.token = TokenInfo{TTL: 2 * 24 * time.Hour} }, nil, "expires soon"},
		{"root token", func(r *fakeReader) { r.token = TokenInfo{Policies: []string{"root"}} }, nil, "root token"},
		{"plain http", func(r *fakeReader) {}, func() { t.Setenv("VAULT_ADDR", "http://vault:8200") }, "plain HTTP"},
		{"skip verify", func(r *fakeReader) {}, func() { t.Setenv("VAULT_SKIP_VERIFY", "true") }, "certificate verification is disabled"},
		{"unreachable", func(r *fakeReader) { r.tokenErr = &Error{Kind: KindUnavailable, Status: 503} }, nil, "not reachable at startup"},
		{"kv version cannot be verified", func(r *fakeReader) { r.versionErr = &Error{Kind: KindDenied, Hint: "no access"} }, nil, "could not verify the KV version"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := newFake()
			reader.token = TokenInfo{TTL: 30 * 24 * time.Hour}
			tt.setup(reader)
			p, l, err := openWith(t, reader, tt.env, credentials.Overrides{}, credentials.Deps{})
			if err != nil || p == nil {
				t.Fatalf("startup failed: %v", err)
			}
			if !strings.Contains(l.String(), tt.want) || !strings.Contains(l.String(), "level=WARN") {
				t.Fatalf("log = %s, want a warning containing %q", l.String(), tt.want)
			}
		})
	}
}

func TestStartupFailsForARejectedToken(t *testing.T) {
	reader := newFake()
	reader.tokenErr = &Error{Kind: KindDenied, Hint: "the token is invalid or expired", TokenInvalid: true}
	_, _, err := openWith(t, reader, nil, credentials.Overrides{}, credentials.Deps{})
	if err == nil || !strings.Contains(err.Error(), "rejected VAULT_TOKEN") || !strings.Contains(err.Error(), "invalid or expired") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "TOP-SECRET") || !reader.closed {
		t.Fatalf("err = %v closed=%v", err, reader.closed)
	}
}

func TestStartupChecksTheKVVersion(t *testing.T) {
	t.Run("mismatch fails", func(t *testing.T) {
		reader := newFake()
		reader.version = 1
		_, _, err := openWith(t, reader, nil, credentials.Overrides{}, credentials.Deps{}) // configured 2
		if err == nil || !strings.Contains(err.Error(), "kv_version is 2 but mount \"snmp\" is KV version 1") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("match is fine", func(t *testing.T) {
		reader := newFake()
		if _, _, err := openWith(t, reader, nil, credentials.Overrides{}, credentials.Deps{}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("auto with a denied preflight fails", func(t *testing.T) {
		reader := newFake()
		reader.versionErr = &Error{Kind: KindDenied, Hint: "the mount does not exist or the token has no access to it"}
		cli := credentials.Overrides{Blocks: map[string]map[string]string{credentials.NameHashicorp: {"kv_version": "auto"}}}
		_, _, err := openWith(t, reader, nil, cli, credentials.Deps{})
		if err == nil || !strings.Contains(err.Error(), "cannot determine the KV version") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("auto adapts", func(t *testing.T) {
		reader := newFake()
		reader.version = 1
		cli := credentials.Overrides{Blocks: map[string]map[string]string{credentials.NameHashicorp: {"kv_version": "auto"}}}
		if _, _, err := openWith(t, reader, nil, cli, credentials.Deps{}); err != nil {
			t.Fatal(err)
		}
	})
}

func TestDialFailureIsRedacted(t *testing.T) {
	clearVaultEnv(t)
	t.Setenv("VAULT_ADDR", "http://vault:8200")
	t.Setenv("VAULT_MOUNT_PATH", "snmp")
	t.Setenv("VAULT_TOKEN", "hvs.TOP-SECRET-TOKEN")
	sel, err := resolve(t, credentials.Raw{}, credentials.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = credentials.Open(context.Background(), sel, credentials.Deps{
		Hook: DialFunc(func(context.Context, Settings, string) (Reader, error) {
			return nil, errors.New("rejected hvs.TOP-SECRET-TOKEN at http://vault:8200")
		}),
	})
	if err == nil || strings.Contains(err.Error(), "TOP-SECRET") {
		t.Fatalf("err = %v", err)
	}
}

func TestOpenPassesTheFileProfilesToTheProvider(t *testing.T) {
	reader := newFake()
	hostProfile := &config.Auth{Version: 2, Community: "file"}
	deps := credentials.Deps{
		DefaultAuth: &config.Auth{Version: 2, Community: "default-file"},
		Secrets:     map[*config.Auth]credentials.FileSecrets{hostProfile: {Community: true}},
	}
	p, _, err := openWith(t, reader, nil, credentials.Overrides{}, deps)
	if err != nil {
		t.Fatal(err)
	}
	// Nothing in Vault: the host profile's own secrets are used.
	got, err := p.Apply(context.Background(), credentials.Subject{Target: "10.1.2.3"}, hostProfile)
	if err != nil || got != hostProfile {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestOpenedProviderIsClosable(t *testing.T) {
	reader := newFake()
	p, _, err := openWith(t, reader, nil, credentials.Overrides{}, credentials.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	closer, ok := p.(interface{ Close() error })
	if !ok {
		t.Fatal("provider has no Close")
	}
	_ = closer.Close()
	if !reader.closed {
		t.Fatal("reader was not closed")
	}
}

// A token made without the default policy is accepted by Vault but cannot call
// auth/token/lookup-self. Reading secrets does not need that call, so startup
// carries on and only loses the expiry warning.
func TestStartupWithATokenThatCannotLookItselfUp(t *testing.T) {
	denied := &Error{Kind: KindDenied, Hint: "the policy does not allow this path"}
	t.Run("starts with a warning", func(t *testing.T) {
		reader := newFake()
		reader.tokenErr = denied
		p, l, err := openWith(t, reader, nil, credentials.Overrides{}, credentials.Deps{})
		if err != nil || p == nil {
			t.Fatalf("startup failed: %v", err)
		}
		if !strings.Contains(l.String(), "cannot look itself up") || !strings.Contains(l.String(), "level=WARN") {
			t.Fatalf("log = %s", l.String())
		}
	})
	t.Run("the mount check still runs", func(t *testing.T) {
		reader := newFake()
		reader.tokenErr = denied
		reader.version = 1 // configured 2
		_, _, err := openWith(t, reader, nil, credentials.Overrides{}, credentials.Deps{})
		if err == nil || !strings.Contains(err.Error(), "KV version 1") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a bad token still fails", func(t *testing.T) {
		reader := newFake()
		reader.tokenErr = &Error{Kind: KindDenied, Hint: "the token is invalid or expired", TokenInvalid: true}
		if _, _, err := openWith(t, reader, nil, credentials.Overrides{}, credentials.Deps{}); err == nil {
			t.Fatal("a token Vault calls invalid was accepted")
		}
	})
}

// A mount that Vault says is not a KV engine can never work: refuse to start,
// whether or not the version was configured. A mere permission denial on the
// check only warns when the version is explicit.
func TestStartupRefusesAMountThatIsNotKV(t *testing.T) {
	for _, kv := range []string{"2", "1", "auto"} {
		t.Run("kv_version="+kv, func(t *testing.T) {
			reader := newFake()
			reader.versionErr = &Error{Kind: KindMount, Mount: "snmp", Reason: "the mount is not a KV secrets engine"}
			cli := credentials.Overrides{Blocks: map[string]map[string]string{credentials.NameHashicorp: {"kv_version": kv}}}
			_, _, err := openWith(t, reader, nil, cli, credentials.Deps{})
			if err == nil || !strings.Contains(err.Error(), `mount "snmp" cannot be used`) || !strings.Contains(err.Error(), "not a KV secrets engine") {
				t.Fatalf("err = %v", err)
			}
			if !reader.closed {
				t.Fatal("the reader was not closed")
			}
		})
	}
}

func TestInsecureSkipVerifyFlagCanTurnItOffAndOn(t *testing.T) {
	tests := []struct {
		name string
		env  string
		args []string
		want bool
	}{
		{"environment skip, no flag", "true", nil, true},
		{"environment skip, --no-… restores verification", "true", []string{"--no-credentials.hashicorp.insecure-skip-verify"}, false},
		{"environment verify, flag turns skip on", "false", []string{"--credentials.hashicorp.insecure-skip-verify"}, true},
		{"nothing set", "", nil, false},
		{"flag without environment", "", []string{"--credentials.hashicorp.insecure-skip-verify"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearVaultEnv(t)
			t.Setenv("VAULT_ADDR", "https://vault:8200")
			t.Setenv("VAULT_MOUNT_PATH", "snmp")
			t.Setenv("VAULT_SKIP_VERIFY", tt.env)
			app := kingpin.New("mibpool-test", "")
			flags := credentials.AddFlags(app)
			if _, err := app.Parse(tt.args); err != nil {
				t.Fatal(err)
			}
			sel, err := resolve(t, credentials.Raw{}, flags.Overrides())
			if err != nil {
				t.Fatal(err)
			}
			if got := settingsOf(t, sel).InsecureSkipVerify; got != tt.want {
				t.Fatalf("InsecureSkipVerify = %v, want %v", got, tt.want)
			}
		})
	}
}
