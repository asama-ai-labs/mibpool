// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package hashicorp

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/snmp_exporter/config"

	"github.com/asama-ai-labs/mibpool/internal/credentials"
)

// clearVaultEnv keeps the developer's own VAULT_* variables out of a test.
func clearVaultEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"VAULT_ADDR", "VAULT_TOKEN", "VAULT_MOUNT_PATH", "VAULT_NAMESPACE",
		"VAULT_CACERT", "VAULT_CAPATH", "VAULT_SKIP_VERIFY", "VAULT_MAX_RETRIES",
		"VAULT_CLIENT_CERT", "VAULT_CLIENT_KEY", "VAULT_TLS_SERVER_NAME", "VAULT_HTTP_PROXY",
		"VAULT_AGENT_ADDR", "VAULT_PROXY_ADDR", "VAULT_SRV_LOOKUP", "VAULT_HEADERS",
		"VAULT_CLIENT_TIMEOUT", "VAULT_RATE_LIMIT", "VAULT_CACERT_BYTES", "VAULT_DISABLE_REDIRECTS",
	} {
		t.Setenv(name, "")
	}
}

type recorded struct {
	method, path, token, namespace string
}

// vaultServer is a tiny Vault. Routes are exact paths under /v1/.
type vaultServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []recorded
	routes   map[string]func(w http.ResponseWriter, r *http.Request)
}

func newVaultServer(t *testing.T, tls bool) *vaultServer {
	t.Helper()
	vs := &vaultServer{routes: map[string]func(http.ResponseWriter, *http.Request){}}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vs.mu.Lock()
		vs.requests = append(vs.requests, recorded{r.Method, r.URL.Path, r.Header.Get("X-Vault-Token"), r.Header.Get("X-Vault-Namespace")})
		route := vs.routes[r.URL.Path]
		vs.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if route == nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errors":[]}`))
			return
		}
		route(w, r)
	})
	if tls {
		vs.Server = httptest.NewTLSServer(handler)
	} else {
		vs.Server = httptest.NewServer(handler)
	}
	t.Cleanup(vs.Close)
	return vs
}

func (vs *vaultServer) on(path string, fn func(http.ResponseWriter, *http.Request)) {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	vs.routes["/v1/"+path] = fn
}

func (vs *vaultServer) json(path string, status int, body string) {
	vs.on(path, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
}

func (vs *vaultServer) seen() []recorded {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	return append([]recorded(nil), vs.requests...)
}

func (vs *vaultServer) countPath(path string) int {
	n := 0
	for _, r := range vs.seen() {
		if r.path == "/v1/"+path {
			n++
		}
	}
	return n
}

func kv2Body(data string) string {
	return `{"data":{"data":` + data + `,"metadata":{"version":3,"deletion_time":""}}}`
}

func dial(t *testing.T, vs *vaultServer, mutate func(*Settings)) Reader {
	t.Helper()
	clearVaultEnv(t)
	settings := testSettings()
	settings.Address = vs.URL
	if mutate != nil {
		mutate(&settings)
	}
	reader, err := dialSDK(context.Background(), settings, "lab-token")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() })
	return reader
}

func TestReaderReadsKVv2(t *testing.T) {
	vs := newVaultServer(t, false)
	vs.json("snmp/data/10.1.2.3", 200, kv2Body(`{"community":"public","number":1234,"decimal":1.5}`))
	reader := dial(t, vs, nil)
	data, err := reader.Read(context.Background(), "10.1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	if data["community"] != "public" {
		t.Fatalf("data = %v", data)
	}
	if n, ok := data["number"].(json.Number); !ok || n.String() != "1234" {
		t.Fatalf("number = %#v, want json.Number", data["number"])
	}
	seen := vs.seen()
	if len(seen) != 1 || seen[0].token != "lab-token" || seen[0].namespace != "" || seen[0].method != "GET" {
		t.Fatalf("requests = %+v", seen)
	}
}

func TestReaderReadsKVv1(t *testing.T) {
	vs := newVaultServer(t, false)
	vs.json("snmp1/10.1.2.3", 200, `{"data":{"community":"kv1"}}`)
	reader := dial(t, vs, func(s *Settings) { s.Mount, s.KVVersion = "snmp1", "1" })
	data, err := reader.Read(context.Background(), "10.1.2.3")
	if err != nil || data["community"] != "kv1" {
		t.Fatalf("data = %v, err = %v", data, err)
	}
}

func TestReaderPaths(t *testing.T) {
	vs := newVaultServer(t, false)
	vs.json("tenants/abc/data/10.1.2.3", 200, kv2Body(`{"community":"nested"}`))
	vs.json("snmp/data/abc@gmail.com/10.1.2.3", 200, kv2Body(`{"community":"sub"}`))
	vs.json("snmp/data/2001:db8::1", 200, kv2Body(`{"community":"v6"}`))

	nested := dial(t, vs, func(s *Settings) { s.Mount = "tenants/abc" })
	if data, err := nested.Read(context.Background(), "10.1.2.3"); err != nil || data["community"] != "nested" {
		t.Fatalf("mount with a slash: %v, %v", data, err)
	}
	flat := dial(t, vs, nil)
	if data, err := flat.Read(context.Background(), "abc@gmail.com/10.1.2.3"); err != nil || data["community"] != "sub" {
		t.Fatalf("subfolder with @: %v, %v", data, err)
	}
	if data, err := flat.Read(context.Background(), "2001:db8::1"); err != nil || data["community"] != "v6" {
		t.Fatalf("ipv6: %v, %v", data, err)
	}
}

func TestReaderClassifiesVaultAnswers(t *testing.T) {
	vs := newVaultServer(t, false)
	vs.json("snmp/data/missing", 404, `{"errors":[]}`)
	vs.json("snmp/data/policy", 403, `{"errors":["1 error occurred:\n\t* permission denied\n\n"]}`)
	vs.json("snmp/data/token", 403, `{"errors":["2 errors occurred:\n\t* permission denied\n\t* invalid token\n\n"]}`)
	vs.json("snmp/data/sealed", 503, `{"errors":["Vault is sealed"]}`)
	vs.json("snmp/data/broken", 500, `{"errors":["boom with a secret-looking string"]}`)
	vs.json("snmp/data/busy", 429, `{"errors":["rate limited"]}`)
	reader := dial(t, vs, nil)

	tests := []struct {
		path   string
		kind   string
		status int
		hint   string
	}{
		{"missing", KindNotFound, 0, ""},
		{"policy", KindDenied, 403, "KV v2 policy must name <mount>/data/<path>"},
		{"token", KindDenied, 403, "token is invalid or expired"},
		{"sealed", KindUnavailable, 503, ""},
		{"broken", KindUnavailable, 500, ""},
		{"busy", KindUnavailable, 429, ""},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			_, err := reader.Read(context.Background(), tt.path)
			vaultErr := vaultError(t, err)
			if vaultErr.Kind != tt.kind || vaultErr.Status != tt.status || !strings.Contains(vaultErr.Hint, tt.hint) {
				t.Fatalf("err = %+v", vaultErr)
			}
			if strings.Contains(vaultErr.Error(), "secret-looking") || strings.Contains(vaultErr.Error(), "permission") {
				t.Fatalf("public message repeats Vault's text: %q", vaultErr.Error())
			}
		})
	}
	// A bad or expired token is told apart from a policy that lacks the path.
	for path, wantInvalid := range map[string]bool{"policy": false, "token": true} {
		_, err := reader.Read(context.Background(), path)
		if got := vaultError(t, err).TokenInvalid; got != wantInvalid {
			t.Errorf("%s: TokenInvalid = %v, want %v", path, got, wantInvalid)
		}
	}
	// The SDK's own retries are off: one request per read, even for a sealed Vault.
	before := vs.countPath("snmp/data/sealed")
	start := time.Now()
	_, _ = reader.Read(context.Background(), "sealed")
	if vs.countPath("snmp/data/sealed")-before != 1 || time.Since(start) > time.Second {
		t.Fatalf("a sealed read must be one fast request")
	}
}

// Vault answers 404 with the deletion metadata for a soft-deleted KV v2 secret,
// and the SDK reports it without an error. The provider treats it as missing.
func TestSoftDeletedSecretIsNotFound(t *testing.T) {
	vs := newVaultServer(t, false)
	vs.json("snmp/data/10.1.2.3", 404, `{"data":{"data":null,"metadata":{"deletion_time":"2026-11-17T06:00:00Z","destroyed":false,"version":2}}}`)
	reader := dial(t, vs, nil)
	data, err := reader.Read(context.Background(), "10.1.2.3")
	if err != nil && vaultError(t, err).Kind != KindNotFound {
		t.Fatalf("err = %v", err)
	}
	if len(data) != 0 {
		t.Fatalf("data = %v", data)
	}
	p := newProvider(t, reader, nil)
	_, perr := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
	if e := vaultError(t, perr); e.Kind != KindNotFound {
		t.Fatalf("provider err = %+v", e)
	}
}

func TestReaderUnreachableAndSlow(t *testing.T) {
	vs := newVaultServer(t, false)
	vs.on("snmp/data/slow", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(3 * time.Second):
		case <-r.Context().Done():
		}
	})
	slow := dial(t, vs, func(s *Settings) { s.Timeout = 100 * time.Millisecond })
	start := time.Now()
	_, err := slow.Read(context.Background(), "slow")
	if e := vaultError(t, err); e.Kind != KindUnavailable {
		t.Fatalf("slow: %+v", e)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("slow Vault was not cut off by the timeout")
	}

	dead := newVaultServer(t, false)
	reader := dial(t, dead, nil)
	dead.Close()
	_, err = reader.Read(context.Background(), "10.1.2.3")
	if e := vaultError(t, err); e.Kind != KindUnavailable {
		t.Fatalf("unreachable: %+v", e)
	}
}

func TestMountVersion(t *testing.T) {
	vs := newVaultServer(t, false)
	vs.json("sys/internal/ui/mounts/snmp", 200, `{"data":{"type":"kv","options":{"version":"2"}}}`)
	vs.json("sys/internal/ui/mounts/snmp1", 200, `{"data":{"type":"kv","options":{"version":"1"}}}`)
	vs.json("sys/internal/ui/mounts/plain", 200, `{"data":{"type":"kv","options":null}}`)
	vs.json("sys/internal/ui/mounts/tenants/abc", 200, `{"data":{"type":"kv","options":{"version":"2"}}}`)
	vs.json("sys/internal/ui/mounts/pki", 200, `{"data":{"type":"pki","options":null}}`)
	vs.json("sys/internal/ui/mounts/future", 200, `{"data":{"type":"kv","options":{"version":"9"}}}`)
	vs.json("sys/internal/ui/mounts/nope", 403, `{"errors":["permission denied"]}`)
	vs.json("sys/internal/ui/mounts/down", 503, `{"errors":["Vault is sealed"]}`)

	for mount, want := range map[string]int{"snmp": 2, "snmp1": 1, "plain": 1, "tenants/abc": 2} {
		reader := dial(t, vs, func(s *Settings) { s.Mount = mount })
		if got, err := reader.MountVersion(context.Background()); err != nil || got != want {
			t.Errorf("%s: %d, %v; want %d", mount, got, err, want)
		}
	}
	// A mount Vault describes but that is not a usable KV engine is a different
	// failure from "no access": it can never work.
	for mount, kind := range map[string]string{"pki": KindMount, "future": KindMount, "nope": KindDenied, "down": KindUnavailable} {
		reader := dial(t, vs, func(s *Settings) { s.Mount = mount })
		_, err := reader.MountVersion(context.Background())
		if e := vaultError(t, err); e.Kind != kind {
			t.Errorf("%s: %+v, want %s", mount, e, kind)
		}
	}
	// An unknown mount is a 403: the hint must say so, not blame the policy path.
	reader := dial(t, vs, func(s *Settings) { s.Mount = "nope" })
	_, err := reader.MountVersion(context.Background())
	if e := vaultError(t, err); !strings.Contains(e.Hint, "mount does not exist or the token has no access") {
		t.Fatalf("hint = %q", e.Hint)
	}
}

func TestAutoDetectsTheVersionOnceAndUsesIt(t *testing.T) {
	vs := newVaultServer(t, false)
	vs.json("sys/internal/ui/mounts/snmp1", 200, `{"data":{"type":"kv","options":{"version":"1"}}}`)
	vs.json("snmp1/10.1.2.3", 200, `{"data":{"community":"kv1"}}`)
	vs.json("sys/internal/ui/mounts/snmp", 200, `{"data":{"type":"kv","options":{"version":"2"}}}`)
	vs.json("snmp/data/10.1.2.3", 200, kv2Body(`{"community":"kv2"}`))

	v1 := dial(t, vs, func(s *Settings) { s.Mount, s.KVVersion = "snmp1", "auto" })
	for i := 0; i < 3; i++ {
		if data, err := v1.Read(context.Background(), "10.1.2.3"); err != nil || data["community"] != "kv1" {
			t.Fatalf("auto v1: %v, %v", data, err)
		}
	}
	v2 := dial(t, vs, func(s *Settings) { s.KVVersion = "auto" })
	if data, err := v2.Read(context.Background(), "10.1.2.3"); err != nil || data["community"] != "kv2" {
		t.Fatalf("auto v2: %v, %v", data, err)
	}
	if n := vs.countPath("sys/internal/ui/mounts/snmp1"); n != 1 {
		t.Fatalf("preflight requests = %d, want 1 (cached)", n)
	}
	// A missing secret under auto stays "not found". Guessing v2 then v1 would
	// turn it into a 403 for a narrow policy.
	vs.json("snmp/data/gone", 404, `{"errors":[]}`)
	vs.json("snmp/gone", 403, `{"errors":["permission denied"]}`)
	if _, err := v2.Read(context.Background(), "gone"); vaultError(t, err).Kind != KindNotFound {
		t.Fatalf("auto turned a missing secret into %v", err)
	}
	if vs.countPath("snmp/gone") != 0 {
		t.Fatal("auto tried a v1 path on a v2 mount")
	}
}

func TestAutoFailsClearlyWhenThePreflightIsDenied(t *testing.T) {
	vs := newVaultServer(t, false)
	vs.json("sys/internal/ui/mounts/snmp", 403, `{"errors":["permission denied"]}`)
	reader := dial(t, vs, func(s *Settings) { s.KVVersion = "auto" })
	_, err := reader.Read(context.Background(), "10.1.2.3")
	if e := vaultError(t, err); e.Kind != KindDenied {
		t.Fatalf("err = %+v", e)
	}
}

func TestReaderToken(t *testing.T) {
	vs := newVaultServer(t, false)
	vs.json("auth/token/lookup-self", 200, `{"data":{"ttl":3600,"renewable":true,"policies":["default","mibpool"]}}`)
	reader := dial(t, vs, nil)
	info, err := reader.Token(context.Background())
	if err != nil || info.TTL != time.Hour || !info.Renewable || len(info.Policies) != 2 {
		t.Fatalf("info = %+v, %v", info, err)
	}

	vs.json("auth/token/lookup-self", 200, `{"data":{"ttl":0,"renewable":false,"policies":["root"]}}`)
	if info, err := reader.Token(context.Background()); err != nil || info.TTL != 0 || info.Policies[0] != "root" {
		t.Fatalf("root token: %+v, %v", info, err)
	}
	vs.json("auth/token/lookup-self", 403, `{"errors":["permission denied","invalid token"]}`)
	if _, err := reader.Token(context.Background()); vaultError(t, err).Kind != KindDenied {
		t.Fatalf("err = %v", err)
	}
	vs.json("auth/token/lookup-self", 503, `{"errors":["Vault is sealed"]}`)
	if _, err := reader.Token(context.Background()); vaultError(t, err).Kind != KindUnavailable {
		t.Fatalf("err = %v", err)
	}
}

func TestReaderNamespaceHeader(t *testing.T) {
	vs := newVaultServer(t, false)
	vs.json("snmp/data/10.1.2.3", 200, kv2Body(`{"community":"x"}`))
	dial(t, vs, func(s *Settings) { s.Namespace = "team-a" }).Read(context.Background(), "10.1.2.3") //nolint:errcheck
	dial(t, vs, nil).Read(context.Background(), "10.1.2.3")                                          //nolint:errcheck
	seen := vs.seen()
	if len(seen) != 2 || seen[0].namespace != "team-a" || seen[1].namespace != "" {
		t.Fatalf("requests = %+v", seen)
	}
}

// The settings are authoritative: a VAULT_NAMESPACE left in the environment
// must not leak into a provider configured without one.
func TestEnvNamespaceDoesNotOverrideSettings(t *testing.T) {
	vs := newVaultServer(t, false)
	vs.json("snmp/data/10.1.2.3", 200, kv2Body(`{"community":"x"}`))
	clearVaultEnv(t)
	t.Setenv("VAULT_NAMESPACE", "from-env")
	settings := testSettings()
	settings.Address = vs.URL
	reader, err := dialSDK(context.Background(), settings, "tok")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = reader.Read(context.Background(), "10.1.2.3")
	if seen := vs.seen(); len(seen) != 1 || seen[0].namespace != "" {
		t.Fatalf("requests = %+v", seen)
	}
}

func TestCloseClearsTheToken(t *testing.T) {
	vs := newVaultServer(t, false)
	vs.json("snmp/data/10.1.2.3", 200, kv2Body(`{"community":"x"}`))
	reader := dial(t, vs, nil)
	_, _ = reader.Read(context.Background(), "10.1.2.3")
	_ = reader.Close()
	_, _ = reader.Read(context.Background(), "10.1.2.3")
	seen := vs.seen()
	if len(seen) != 2 || seen[0].token != "lab-token" || seen[1].token != "" {
		t.Fatalf("requests = %+v", seen)
	}
}

func TestReaderTLS(t *testing.T) {
	vs := newVaultServer(t, true)
	vs.json("snmp/data/10.1.2.3", 200, kv2Body(`{"community":"tls"}`))

	// Without a CA the self-signed test certificate is refused.
	strict := dial(t, vs, nil)
	if _, err := strict.Read(context.Background(), "10.1.2.3"); vaultError(t, err).Kind != KindUnavailable {
		t.Fatalf("an untrusted certificate must fail: %v", err)
	}

	// VAULT_CACERT trusts exactly that certificate.
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: vs.Certificate().Raw})
	if err := os.WriteFile(caFile, pemBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	trusted := dial(t, vs, func(s *Settings) { s.CACert = caFile })
	if data, err := trusted.Read(context.Background(), "10.1.2.3"); err != nil || data["community"] != "tls" {
		t.Fatalf("with a CA file: %v, %v", data, err)
	}

	// Skipping verification is explicit.
	insecure := dial(t, vs, func(s *Settings) { s.InsecureSkipVerify = true })
	if data, err := insecure.Read(context.Background(), "10.1.2.3"); err != nil || data["community"] != "tls" {
		t.Fatalf("with skip-verify: %v, %v", data, err)
	}
}

func TestDialRejectsABadEnvironmentWithoutEchoingIt(t *testing.T) {
	clearVaultEnv(t)
	t.Setenv("VAULT_MAX_RETRIES", "not-a-number")
	settings := testSettings()
	settings.Address = "http://127.0.0.1:1"
	_, err := dialSDK(context.Background(), settings, "tok")
	if err == nil || strings.Contains(err.Error(), "not-a-number") {
		t.Fatalf("err = %v", err)
	}
}

// End to end through the real SDK: the provider, a fake Vault, a v3 profile.
func TestProviderThroughTheRealSDK(t *testing.T) {
	vs := newVaultServer(t, false)
	vs.json("snmp/data/abc@gmail.com/10.1.2.3", 200, kv2Body(`{"username":"u","password":"a","priv_password":"p"}`))
	reader := dial(t, vs, nil)
	p := newProvider(t, reader, func(s *Settings) { s.PathTemplate = "abc@gmail.com/{{ip}}" })
	got, err := p.Apply(context.Background(), credentials.Subject{Target: "10.1.2.3"}, &config.Auth{Version: 3, SecurityLevel: "authPriv"})
	if err != nil || got.Username != "u" || got.Password != "a" || got.PrivPassword != "p" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if seen := vs.seen(); len(seen) != 1 || seen[0].path != "/v1/snmp/data/abc@gmail.com/10.1.2.3" {
		t.Fatalf("requests = %+v", seen)
	}
}

// VAULT_AGENT_ADDR makes the SDK talk to that address instead of the one
// configured. mibpool must always use the configured address.
func TestAgentAddressInTheEnvironmentDoesNotRedirectRequests(t *testing.T) {
	vs := newVaultServer(t, false)
	vs.json("snmp/data/10.1.2.3", 200, kv2Body(`{"community":"x"}`))
	clearVaultEnv(t)
	t.Setenv("VAULT_AGENT_ADDR", "http://127.0.0.1:1") // nothing listens here
	settings := testSettings()
	settings.Address = vs.URL
	reader, err := dialSDK(context.Background(), settings, "tok")
	if err != nil {
		t.Fatal(err)
	}
	data, err := reader.Read(context.Background(), "10.1.2.3")
	if err != nil || data["community"] != "x" {
		t.Fatalf("data = %v, err = %v: the request did not reach the configured address", data, err)
	}
	if len(vs.seen()) != 1 {
		t.Fatalf("requests to the configured address = %d, want 1", len(vs.seen()))
	}
}

// VAULT_SKIP_VERIFY=true switches certificate checks off in the SDK before our
// settings are applied. A setting that says "verify" must win over it.
func TestResolvedSettingWinsOverSkipVerifyInTheEnvironment(t *testing.T) {
	vs := newVaultServer(t, true)
	vs.json("snmp/data/10.1.2.3", 200, kv2Body(`{"community":"tls"}`))
	for _, tt := range []struct {
		name string
		skip bool
		ok   bool
	}{
		{"settings verify, environment says skip", false, false},
		{"settings skip, environment says skip", true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			clearVaultEnv(t)
			t.Setenv("VAULT_SKIP_VERIFY", "true")
			settings := testSettings()
			settings.Address = vs.URL
			settings.InsecureSkipVerify = tt.skip
			reader, err := dialSDK(context.Background(), settings, "tok")
			if err != nil {
				t.Fatal(err)
			}
			_, err = reader.Read(context.Background(), "10.1.2.3")
			if tt.ok && err != nil {
				t.Fatalf("read failed: %v", err)
			}
			if !tt.ok && (err == nil || vaultError(t, err).Kind != KindUnavailable) {
				t.Fatalf("certificate checking was not restored, err = %v", err)
			}
		})
	}
}
