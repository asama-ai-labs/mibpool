// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package hashicorp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/snmp_exporter/config"

	"github.com/asama-ai-labs/mibpool/internal/credentials"
)

// fakeReader is an in-memory Vault.
type fakeReader struct {
	mu      sync.Mutex
	secrets map[string]map[string]any
	errs    map[string]*Error // per path; checked before secrets
	calls   map[string]int
	// block makes Read wait for the context instead of answering.
	block bool
	// delay slows every Read.
	delay time.Duration

	token      TokenInfo
	tokenErr   error
	version    int
	versionErr error
	closed     bool
}

func newFake() *fakeReader {
	return &fakeReader{
		secrets: map[string]map[string]any{},
		errs:    map[string]*Error{},
		calls:   map[string]int{},
		version: 2,
	}
}

func (f *fakeReader) Read(ctx context.Context, path string) (map[string]any, error) {
	f.mu.Lock()
	f.calls[path]++
	err := f.errs[path]
	data, ok := f.secrets[path]
	block, delay := f.block, f.delay
	f.mu.Unlock()
	if block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err != nil {
		cp := *err
		return nil, &cp
	}
	if !ok {
		return nil, &Error{Kind: KindNotFound}
	}
	out := make(map[string]any, len(data))
	for k, v := range data {
		out[k] = v
	}
	return out, nil
}

func (f *fakeReader) Token(context.Context) (TokenInfo, error) { return f.token, f.tokenErr }
func (f *fakeReader) MountVersion(context.Context) (int, error) {
	return f.version, f.versionErr
}
func (f *fakeReader) Close() error { f.closed = true; return nil }

func (f *fakeReader) set(path string, data map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.secrets[path] = data
	delete(f.errs, path)
}

func (f *fakeReader) fail(path string, err *Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errs[path] = err
}

func (f *fakeReader) clear(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.errs, path)
	delete(f.secrets, path)
}

func (f *fakeReader) count(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[path]
}

func (f *fakeReader) total() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		n += c
	}
	return n
}

func testSettings() Settings {
	return Settings{
		Address:      "http://127.0.0.1:8200",
		Mount:        "snmp",
		KVVersion:    "2",
		PathTemplate: "{{ip}}",
		Timeout:      time.Second,
		Fields: Fields{
			Username: "username", Password: "password",
			PrivPassword: "priv_password", Community: "community",
		},
	}
}

// fastRetry removes the wait between attempts for the length of one test.
func fastRetry(t *testing.T) {
	t.Helper()
	old := retryBackoff
	retryBackoff = time.Millisecond
	t.Cleanup(func() { retryBackoff = old })
}

func newProvider(t *testing.T, reader Reader, mutate func(*Settings)) *Provider {
	t.Helper()
	settings := testSettings()
	if mutate != nil {
		mutate(&settings)
	}
	p, err := New(reader, settings)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// clock is a fake time source for the cache.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock(p *Provider) *clock {
	c := &clock{now: time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)}
	p.cache.now = func() time.Time {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.now
	}
	return c
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func sub(target string) credentials.Subject { return credentials.Subject{Target: target} }

var (
	v2c         = &config.Auth{Version: 2}
	v3NoAuth    = &config.Auth{Version: 3, SecurityLevel: "noAuthNoPriv"}
	v3AuthNoPrv = &config.Auth{Version: 3, SecurityLevel: "authNoPriv", AuthProtocol: "SHA"}
	v3AuthPriv  = &config.Auth{Version: 3, SecurityLevel: "authPriv", AuthProtocol: "SHA", PrivProtocol: "AES"}
)

func full(user string) map[string]any {
	return map[string]any{"username": user, "password": user + "-auth", "priv_password": user + "-priv", "community": user + "-comm"}
}

func vaultError(t *testing.T, err error) *Error {
	t.Helper()
	var vaultErr *Error
	if !errors.As(err, &vaultErr) {
		t.Fatalf("err = %v (%T), want *Error", err, err)
	}
	return vaultErr
}

func TestApplyOverlaysOnlyWhatTheProfileNeeds(t *testing.T) {
	reader := newFake()
	reader.set("10.1.2.3", full("dev"))
	p := newProvider(t, reader, nil)

	tests := []struct {
		name string
		base *config.Auth
		want config.Auth
	}{
		{"v2c", v2c, config.Auth{Version: 2, Community: "dev-comm"}},
		{"v3 noAuthNoPriv", v3NoAuth, config.Auth{Version: 3, SecurityLevel: "noAuthNoPriv", Username: "dev"}},
		{"v3 authNoPriv", v3AuthNoPrv, config.Auth{Version: 3, SecurityLevel: "authNoPriv", AuthProtocol: "SHA", Username: "dev", Password: "dev-auth"}},
		{"v3 authPriv", v3AuthPriv, config.Auth{Version: 3, SecurityLevel: "authPriv", AuthProtocol: "SHA", PrivProtocol: "AES", Username: "dev", Password: "dev-auth", PrivPassword: "dev-priv"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := *tt.base
			got, err := p.Apply(context.Background(), sub("10.1.2.3"), tt.base)
			if err != nil {
				t.Fatal(err)
			}
			if *got != tt.want {
				t.Fatalf("got %+v, want %+v", *got, tt.want)
			}
			if got == tt.base || *tt.base != before {
				t.Fatal("the shared profile was modified or returned")
			}
		})
	}
}

func TestApplyUsesConfiguredFieldNames(t *testing.T) {
	reader := newFake()
	reader.set("10.1.2.3", map[string]any{"snmp_user": "u", "snmp_pass": "a", "snmp_priv": "p"})
	p := newProvider(t, reader, func(s *Settings) {
		s.Fields = Fields{Username: "snmp_user", Password: "snmp_pass", PrivPassword: "snmp_priv", Community: "c"}
	})
	got, err := p.Apply(context.Background(), sub("10.1.2.3"), v3AuthPriv)
	if err != nil || got.Username != "u" || got.Password != "a" || got.PrivPassword != "p" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestApplyReadsTenantSubfolder(t *testing.T) {
	reader := newFake()
	reader.set("abc@gmail.com/10.1.2.3", full("abc"))
	reader.set("10.1.2.3", full("root")) // must not be read
	p := newProvider(t, reader, func(s *Settings) { s.PathTemplate = "abc@gmail.com/{{ip}}" })
	got, err := p.Apply(context.Background(), sub("10.1.2.3:161"), v3AuthPriv)
	if err != nil || got.Username != "abc" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if reader.count("10.1.2.3") != 0 {
		t.Fatal("read the root-level secret")
	}
}

func TestApplyDefaultSecret(t *testing.T) {
	t.Run("derived from the template", func(t *testing.T) {
		reader := newFake()
		reader.set("abc@gmail.com/default", full("shared"))
		p := newProvider(t, reader, func(s *Settings) { s.PathTemplate = "abc@gmail.com/{{ip}}" })
		got, err := p.Apply(context.Background(), sub("10.9.9.9"), v2c)
		if err != nil || got.Community != "shared-comm" {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
	t.Run("explicit default_path", func(t *testing.T) {
		reader := newFake()
		reader.set("shared/pdus", full("pdus"))
		p := newProvider(t, reader, func(s *Settings) { s.DefaultPath = "shared/pdus" })
		got, err := p.Apply(context.Background(), sub("10.9.9.9"), v2c)
		if err != nil || got.Community != "pdus-comm" {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
	t.Run("device secret wins", func(t *testing.T) {
		reader := newFake()
		reader.set("10.1.2.3", full("dev"))
		reader.set("default", full("shared"))
		p := newProvider(t, reader, nil)
		got, _ := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
		if got == nil || got.Community != "dev-comm" {
			t.Fatalf("got %+v", got)
		}
		if reader.count("default") != 0 {
			t.Fatal("read the default secret although the device had its own")
		}
	})
}

func TestApplyMissingKeyFallsThrough(t *testing.T) {
	reader := newFake()
	reader.set("10.1.2.3", map[string]any{"username": "onlyuser"}) // authPriv needs three keys
	reader.set("default", full("shared"))
	p := newProvider(t, reader, nil)
	got, err := p.Apply(context.Background(), sub("10.1.2.3"), v3AuthPriv)
	if err != nil || got.Username != "shared" {
		t.Fatalf("got %+v, %v", got, err)
	}

	// With nothing to fall back to, the error names the missing key.
	reader.clear("default")
	p = newProvider(t, reader, nil)
	_, err = p.Apply(context.Background(), sub("10.1.2.3"), v3AuthPriv)
	vaultErr := vaultError(t, err)
	if vaultErr.Kind != KindNotFound || vaultErr.Field != "password" || vaultErr.Path != "10.1.2.3" || vaultErr.Mount != "snmp" {
		t.Fatalf("err = %+v", vaultErr)
	}
	if !errors.Is(err, credentials.ErrNotFound) || vaultErr.HTTPStatus() != http.StatusBadRequest {
		t.Fatalf("not-found must map to 400 and ErrNotFound: %v", err)
	}
	msg, attrs := vaultErr.LogRecord()
	if !strings.Contains(msg, "missing a required key") || fmt.Sprint(attrs) != "[mount snmp path 10.1.2.3 key password]" {
		t.Fatalf("log = %q %v", msg, attrs)
	}
}

func TestApplyNotFoundAnywhere(t *testing.T) {
	p := newProvider(t, newFake(), nil)
	_, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
	vaultErr := vaultError(t, err)
	if vaultErr.Kind != KindNotFound || vaultErr.Field != "" || vaultErr.Path != "10.1.2.3" {
		t.Fatalf("err = %+v", vaultErr)
	}
	if msg, _ := vaultErr.LogRecord(); msg != "HashiCorp Vault secret not found" {
		t.Fatalf("log message = %q", msg)
	}
}

func TestApplyFallsBackToFileSecrets(t *testing.T) {
	hostProfile := &config.Auth{Version: 2, Community: "from-file"}
	defaultProfile := &config.Auth{Version: 2, Community: "default-file"}

	t.Run("host profile", func(t *testing.T) {
		p := newProvider(t, newFake(), nil)
		p.fileSecrets = map[*config.Auth]credentials.FileSecrets{hostProfile: {Community: true}}
		got, err := p.Apply(context.Background(), sub("10.1.2.3"), hostProfile)
		if err != nil || got != hostProfile {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
	t.Run("default_auth profile", func(t *testing.T) {
		bare := &config.Auth{Version: 2}
		p := newProvider(t, newFake(), nil)
		p.defaultProfile = defaultProfile
		p.fileSecrets = map[*config.Auth]credentials.FileSecrets{bare: {}, defaultProfile: {Community: true}}
		got, err := p.Apply(context.Background(), sub("10.1.2.3"), bare)
		if err != nil || got.Community != "default-file" || got == defaultProfile {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
	t.Run("a v3 default profile does not supply a community", func(t *testing.T) {
		bare := &config.Auth{Version: 2}
		v3Default := &config.Auth{Version: 3, SecurityLevel: "noAuthNoPriv", Username: "u"}
		p := newProvider(t, newFake(), nil)
		p.defaultProfile = v3Default
		p.fileSecrets = map[*config.Auth]credentials.FileSecrets{bare: {}, v3Default: {Username: true}}
		if _, err := p.Apply(context.Background(), sub("10.1.2.3"), bare); err == nil {
			t.Fatal("expected not found")
		}
	})
}

func TestApplyInvalidValueStopsTheChain(t *testing.T) {
	reader := newFake()
	reader.set("10.1.2.3", map[string]any{"community": true})
	reader.set("default", full("shared")) // must not silently replace a broken device secret
	p := newProvider(t, reader, nil)
	_, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
	vaultErr := vaultError(t, err)
	if vaultErr.Kind != KindInvalid || vaultErr.Field != "community" || vaultErr.HTTPStatus() != http.StatusBadRequest {
		t.Fatalf("err = %+v", vaultErr)
	}
	if reader.count("default") != 0 {
		t.Fatal("fell through to the default secret")
	}
}

// A key that is missing must not hide a key that is unusable: the unusable value
// is a broken secret and stops the chain, instead of the default secret being
// used in its place.
func TestInvalidValueIsNotHiddenByAMissingKey(t *testing.T) {
	reader := newFake()
	// authPriv needs username, password and priv_password: the username is
	// missing and the password is a boolean.
	reader.set("10.1.2.3", map[string]any{"password": true, "priv_password": "p"})
	reader.set("default", full("shared"))
	p := newProvider(t, reader, nil)
	_, err := p.Apply(context.Background(), sub("10.1.2.3"), v3AuthPriv)
	e := vaultError(t, err)
	if e.Kind != KindInvalid || e.Field != "password" || e.HTTPStatus() != http.StatusBadRequest {
		t.Fatalf("err = %+v, want an unusable password", e)
	}
	if reader.count("default") != 0 {
		t.Fatal("fell through to the default secret although a value was unusable")
	}

	// A key that is only missing still falls through, as before.
	reader.set("10.1.2.4", map[string]any{"password": "a", "priv_password": "p"})
	got, err := p.Apply(context.Background(), sub("10.1.2.4"), v3AuthPriv)
	if err != nil || got.Username != "shared" {
		t.Fatalf("missing key must fall through: %+v, %v", got, err)
	}

	// An unusable value in a key the profile does not need is ignored.
	reader.set("10.1.2.5", map[string]any{"community": "c", "password": true})
	if got, err := p.Apply(context.Background(), sub("10.1.2.5"), v2c); err != nil || got.Community != "c" {
		t.Fatalf("unneeded bad key: %+v, %v", got, err)
	}
}

func TestApplyTargetErrors(t *testing.T) {
	reader := newFake()
	reader.set("10.1.2.3", full("dev"))
	p := newProvider(t, reader, nil)
	_, err := p.Apply(context.Background(), sub("bmc.example.com"), v2c)
	if e := vaultError(t, err); e.Kind != KindTarget || e.Error() != "target must be an IP address" || e.HTTPStatus() != 400 {
		t.Fatalf("err = %+v", e)
	}
	if _, err := p.Apply(context.Background(), sub("10.1.2.3"), nil); err == nil {
		t.Fatal("nil base accepted")
	}

	p = newProvider(t, reader, func(s *Settings) { s.PathTemplate = "{{hostname}}/{{ip}}" })
	_, err = p.Apply(context.Background(), sub("10.1.2.3"), v2c)
	if e := vaultError(t, err); e.Error() != "hostname is required by the path template" {
		t.Fatalf("err = %v", e)
	}
	if msg, attrs := vaultError(t, err).LogRecord(); msg != "HashiCorp Vault credential request is invalid" || fmt.Sprint(attrs) != "[field hostname problem missing]" {
		t.Fatalf("log = %q %v", msg, attrs)
	}
	// A hostname that tries to leave the folder never reaches Vault.
	_, err = p.Apply(context.Background(), credentials.Subject{Target: "10.1.2.3", Hostname: "../other/10.1.2.3"}, v2c)
	if e := vaultError(t, err); e.Error() != "hostname is not a valid path segment" || e.HTTPStatus() != 400 {
		t.Fatalf("err = %v", e)
	} else if msg, attrs := e.LogRecord(); msg != "HashiCorp Vault credential request is invalid" || fmt.Sprint(attrs) != "[field hostname problem unusable]" {
		t.Fatalf("log = %q %v", msg, attrs)
	}
	if reader.total() != 0 {
		t.Fatalf("Vault was read %d times", reader.total())
	}
}

func TestParseSecretCoercion(t *testing.T) {
	fields := testSettings().Fields
	tests := []struct {
		name    string
		value   any
		want    string
		invalid bool
		missing bool
	}{
		{"text", "public", "public", false, false},
		{"text with spaces kept", " pa ss ", " pa ss ", false, false},
		{"empty text is missing", "", "", false, true},
		{"whole number", json.Number("1234"), "1234", false, false},
		{"negative number", json.Number("-5"), "-5", false, false},
		{"largest exact integer", json.Number("9007199254740992"), "9007199254740992", false, false},
		{"too large to be exact", json.Number("9007199254740993"), "", true, false},
		{"vault rewrote a big number", json.Number("12345678901234567000"), "", true, false},
		{"decimal", json.Number("1.1"), "", true, false},
		{"exponent", json.Number("1e3"), "", true, false},
		{"float64 whole", float64(42), "42", false, false},
		{"float64 fraction", 1.5, "", true, false},
		{"boolean", true, "", true, false},
		{"null", nil, "", true, false},
		{"list", []any{"a"}, "", true, false},
		{"object", map[string]any{"a": "b"}, "", true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := parseSecret(map[string]any{"community": tt.value}, fields)
			reason, bad := data.invalid[fieldCommunity]
			got, ok := data.values[fieldCommunity]
			switch {
			case tt.invalid:
				if !bad || ok {
					t.Fatalf("invalid=%v ok=%v, want invalid", bad, ok)
				}
				if reason == "" || strings.Contains(reason, fmt.Sprint(tt.value)) && tt.value != nil && fmt.Sprint(tt.value) != "true" {
					t.Fatalf("reason %q must not repeat the value", reason)
				}
			case tt.missing:
				if bad || ok {
					t.Fatalf("invalid=%v ok=%v, want missing", bad, ok)
				}
			default:
				if bad || !ok || got != tt.want {
					t.Fatalf("got %q ok=%v invalid=%v, want %q", got, ok, bad, tt.want)
				}
			}
		})
	}
}

func TestParseSecretKeepsOnlyMappedKeys(t *testing.T) {
	data := parseSecret(map[string]any{"community": "c", "unrelated": "x", "token": "t"}, testSettings().Fields)
	if len(data.values) != 1 || data.values[fieldCommunity] != "c" {
		t.Fatalf("values = %v", data.values)
	}
}

func TestOutageRetriesThenReports503(t *testing.T) {
	fastRetry(t)
	reader := newFake()
	reader.fail("10.1.2.3", &Error{Kind: KindUnavailable, Status: 503})
	p := newProvider(t, reader, nil)
	_, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
	vaultErr := vaultError(t, err)
	if vaultErr.Kind != KindUnavailable || vaultErr.HTTPStatus() != http.StatusServiceUnavailable || vaultErr.Status != 503 {
		t.Fatalf("err = %+v", vaultErr)
	}
	if got := reader.count("10.1.2.3"); got != lookupAttempts {
		t.Fatalf("attempts = %d, want %d", got, lookupAttempts)
	}
	if errors.Is(err, credentials.ErrNotFound) {
		t.Fatal("an outage must not look like a missing secret")
	}
	// An outage stops the chain: the YAML profile must not be used.
	if reader.count("default") != 0 {
		t.Fatal("went on to the default secret during an outage")
	}
}

func TestOutageRetrySucceeds(t *testing.T) {
	fastRetry(t)
	reader := newFake()
	reader.set("10.1.2.3", full("dev"))
	flaky := &flakyReader{fakeReader: reader, failures: 2}
	p := newProvider(t, flaky, nil)
	got, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
	if err != nil || got.Community != "dev-comm" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if flaky.attempts != 3 {
		t.Fatalf("attempts = %d", flaky.attempts)
	}
}

type flakyReader struct {
	*fakeReader
	failures int
	attempts int
}

func (f *flakyReader) Read(ctx context.Context, path string) (map[string]any, error) {
	f.attempts++
	if f.attempts <= f.failures {
		return nil, &Error{Kind: KindUnavailable, Status: 500}
	}
	return f.fakeReader.Read(ctx, path)
}

func TestStaleSecretIsUsedOnlyDuringAnOutage(t *testing.T) {
	fastRetry(t)
	reader := newFake()
	reader.set("10.1.2.3", full("dev"))
	p := newProvider(t, reader, nil)
	clk := newClock(p)

	if _, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c); err != nil {
		t.Fatal(err)
	}
	clk.advance(foundTTL + time.Minute) // the cached copy is now old

	reader.fail("10.1.2.3", &Error{Kind: KindUnavailable, Status: 503})
	got, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
	if err != nil || got.Community != "dev-comm" {
		t.Fatalf("outage with an old copy: got %+v, %v", got, err)
	}

	// 403 is never hidden behind an old copy.
	reader.fail("10.1.2.3", &Error{Kind: KindDenied, Hint: "the token is invalid or expired"})
	_, err = p.Apply(context.Background(), sub("10.1.2.3"), v2c)
	if e := vaultError(t, err); e.Kind != KindDenied || e.HTTPStatus() != http.StatusServiceUnavailable {
		t.Fatalf("denied: %+v", e)
	}
	// ...and once denied, an outage can no longer revive the old copy.
	reader.fail("10.1.2.3", &Error{Kind: KindUnavailable})
	if _, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c); err == nil {
		t.Fatal("served an old copy after Vault denied the request")
	}
}

func TestUsingAnOldCopyIsLoggedOncePerMinute(t *testing.T) {
	fastRetry(t)
	reader := newFake()
	reader.set("10.1.2.3", full("dev"))
	p := newProvider(t, reader, nil)
	l := &logs{}
	p.logger = l.logger()
	clk := newClock(p)
	if _, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c); err != nil {
		t.Fatal(err)
	}
	clk.advance(foundTTL + time.Second)
	reader.fail("10.1.2.3", &Error{Kind: KindUnavailable, Status: 503})

	warnings := func() int { return strings.Count(l.String(), "using the last good copy") }
	for i := 0; i < 5; i++ {
		if _, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c); err != nil {
			t.Fatal(err)
		}
	}
	if warnings() != 1 {
		t.Fatalf("warnings = %d, want 1 within a minute:\n%s", warnings(), l.String())
	}
	if !strings.Contains(l.String(), "level=WARN") || !strings.Contains(l.String(), "mount=snmp") || !strings.Contains(l.String(), "path=10.1.2.3") {
		t.Fatalf("log = %s", l.String())
	}
	clk.advance(staleLogEvery + time.Second)
	if _, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c); err != nil {
		t.Fatal(err)
	}
	if warnings() != 2 {
		t.Fatalf("warnings = %d, want 2 after a minute", warnings())
	}
	if strings.Contains(l.String(), "dev-comm") {
		t.Fatal("the log contains a secret value")
	}
}

func TestRemovedSecretIsNotServedFromAnOldCopy(t *testing.T) {
	fastRetry(t)
	reader := newFake()
	reader.set("10.1.2.3", full("dev"))
	p := newProvider(t, reader, nil)
	clk := newClock(p)
	if _, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c); err != nil {
		t.Fatal(err)
	}
	clk.advance(foundTTL + time.Second)
	reader.clear("10.1.2.3")
	if _, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c); !errors.Is(err, credentials.ErrNotFound) {
		t.Fatalf("err = %v, want not found", err)
	}
	clk.advance(missingTTL + time.Second)
	reader.fail("10.1.2.3", &Error{Kind: KindUnavailable})
	if _, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c); err == nil {
		t.Fatal("served a removed secret from an old copy")
	}
}

// A mount that cannot be used is a configuration problem: retrying would not
// help, and it must not be cached.
func TestMountProblemIsNotRetried(t *testing.T) {
	fastRetry(t)
	reader := newFake()
	reader.fail("10.1.2.3", &Error{Kind: KindMount, Reason: "the mount is not a KV secrets engine"})
	p := newProvider(t, reader, nil)
	_, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
	e := vaultError(t, err)
	if e.Kind != KindMount || e.HTTPStatus() != http.StatusServiceUnavailable || e.Mount != "snmp" {
		t.Fatalf("err = %+v", e)
	}
	if n := reader.count("10.1.2.3"); n != 1 {
		t.Fatalf("reads = %d, want 1 (no retries)", n)
	}
	if msg, _ := e.LogRecord(); msg != "HashiCorp Vault mount cannot be used" {
		t.Fatalf("log message = %q", msg)
	}
}

func TestEmptyDataCountsAsDeleted(t *testing.T) {
	// The Vault SDK returns no error and empty data for a deleted KV v2 secret.
	// That is "secret not found", not "a key is missing", and it is remembered
	// as a miss rather than cached as a secret.
	reader := newFake()
	reader.set("10.1.2.3", map[string]any{})
	p := newProvider(t, reader, nil)
	for i := 0; i < 2; i++ {
		_, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
		e := vaultError(t, err)
		if e.Kind != KindNotFound || e.Field != "" {
			t.Fatalf("err = %+v, want secret not found with no key named", e)
		}
	}
	if reader.count("10.1.2.3") != 1 {
		t.Fatalf("reads = %d, want 1 (a deleted secret is a cached miss)", reader.count("10.1.2.3"))
	}
	if _, found, missing := p.cache.fresh("snmp\x0010.1.2.3"); found || !missing {
		t.Fatalf("found=%v missing=%v, want a cached miss", found, missing)
	}
}

func TestFoundSecretsAreCachedForFiveMinutes(t *testing.T) {
	reader := newFake()
	reader.set("10.1.2.3", full("dev"))
	p := newProvider(t, reader, nil)
	clk := newClock(p)
	apply := func() *config.Auth {
		t.Helper()
		got, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	apply()
	clk.advance(foundTTL - time.Second)
	apply()
	if reader.count("10.1.2.3") != 1 {
		t.Fatalf("reads = %d, want 1 within the TTL", reader.count("10.1.2.3"))
	}
	// A rotated secret is picked up once the copy expires.
	reader.set("10.1.2.3", full("rotated"))
	clk.advance(2 * time.Second)
	if got := apply(); got.Community != "rotated-comm" || reader.count("10.1.2.3") != 2 {
		t.Fatalf("got %+v after %d reads", got, reader.count("10.1.2.3"))
	}
}

func TestMissingSecretsAreCachedBriefly(t *testing.T) {
	reader := newFake()
	p := newProvider(t, reader, nil)
	clk := newClock(p)
	for i := 0; i < 3; i++ {
		if _, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c); !errors.Is(err, credentials.ErrNotFound) {
			t.Fatalf("err = %v", err)
		}
	}
	// One read for the device secret and one for default, then both misses are cached.
	if reader.count("10.1.2.3") != 1 || reader.count("default") != 1 {
		t.Fatalf("reads = %d / %d, want 1 / 1", reader.count("10.1.2.3"), reader.count("default"))
	}
	// Once the secret is created it is found within missingTTL.
	reader.set("10.1.2.3", full("new"))
	clk.advance(missingTTL + time.Second)
	got, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
	if err != nil || got.Community != "new-comm" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestConcurrentLookupsShareOneRead(t *testing.T) {
	reader := newFake()
	reader.set("10.1.2.3", full("dev"))
	reader.delay = 50 * time.Millisecond
	p := newProvider(t, reader, nil)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
			if err != nil || got.Community != "dev-comm" {
				t.Errorf("got %+v, %v", got, err)
			}
		}()
	}
	wg.Wait()
	if n := reader.count("10.1.2.3"); n != 1 {
		t.Fatalf("reads = %d, want 1", n)
	}
}

func TestLookupHonoursTheTimeout(t *testing.T) {
	reader := newFake()
	reader.block = true
	p := newProvider(t, reader, func(s *Settings) { s.Timeout = 60 * time.Millisecond })
	start := time.Now()
	_, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
	if e := vaultError(t, err); e.Kind != KindUnavailable {
		t.Fatalf("err = %+v", e)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("took %s, the budget is 60ms", elapsed)
	}
}

func TestCacheReturnsCopies(t *testing.T) {
	reader := newFake()
	reader.set("10.1.2.3", full("dev"))
	p := newProvider(t, reader, nil)
	first, _ := p.secret(context.Background(), "10.1.2.3")
	first.values[fieldCommunity] = "tampered"
	second, _ := p.secret(context.Background(), "10.1.2.3")
	if second.values[fieldCommunity] != "dev-comm" {
		t.Fatalf("cache was modified through a returned value: %q", second.values[fieldCommunity])
	}
}

// Nothing the provider returns or logs may contain a secret value.
func TestFailuresNeverRevealSecretValues(t *testing.T) {
	const secretValue = "S3cr3t-Pa55word"
	reader := newFake()
	reader.set("bad", map[string]any{"community": []any{secretValue}})
	reader.set("short", map[string]any{"community": secretValue})
	p := newProvider(t, reader, func(s *Settings) { s.PathTemplate = "{{hostname}}" })
	for _, host := range []string{"bad", "short", "missing", secretValue + "/x"} {
		for _, base := range []*config.Auth{v2c, v3AuthPriv} {
			_, err := p.Apply(context.Background(), credentials.Subject{Target: "10.1.2.3", Hostname: host}, base)
			if err == nil {
				continue
			}
			text := err.Error()
			if loggable, ok := err.(credentials.Loggable); ok {
				msg, attrs := loggable.LogRecord()
				text += msg + fmt.Sprint(attrs...)
			}
			if strings.Contains(text, secretValue) {
				t.Fatalf("failure for %q leaked a value: %s", host, text)
			}
		}
	}
}

func TestErrorMapping(t *testing.T) {
	tests := []struct {
		kind   string
		status int
	}{
		{KindTarget, 400}, {KindNotFound, 400}, {KindInvalid, 400},
		{KindUnavailable, 503}, {KindDenied, 503}, {KindMount, 503},
	}
	for _, tt := range tests {
		e := &Error{Kind: tt.kind, Mount: "snmp", Path: "p", Field: "community", Hint: "h", Reason: "r"}
		if e.HTTPStatus() != tt.status {
			t.Errorf("%s -> %d, want %d", tt.kind, e.HTTPStatus(), tt.status)
		}
		if (tt.kind == KindNotFound) != errors.Is(e, credentials.ErrNotFound) {
			t.Errorf("%s: ErrNotFound mapping wrong", tt.kind)
		}
		if msg, _ := e.LogRecord(); msg == "" {
			t.Errorf("%s: empty log message", tt.kind)
		}
	}
	var nilErr *Error
	if nilErr.HTTPStatus() != 400 || nilErr.Error() == "" {
		t.Error("nil *Error must be safe")
	}
}

func TestNewValidates(t *testing.T) {
	bad := map[string]func(*Settings){
		"no mount":       func(s *Settings) { s.Mount = "" },
		"bad kv":         func(s *Settings) { s.KVVersion = "3" },
		"bad template":   func(s *Settings) { s.PathTemplate = "../{{ip}}" },
		"bad default":    func(s *Settings) { s.DefaultPath = "a/../b" },
		"no timeout":     func(s *Settings) { s.Timeout = 0 },
		"empty field":    func(s *Settings) { s.Fields.Password = " " },
		"empty template": func(s *Settings) { s.PathTemplate = "" },
	}
	for name, mutate := range bad {
		settings := testSettings()
		mutate(&settings)
		if _, err := New(newFake(), settings); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := New(nil, testSettings()); err == nil {
		t.Error("nil reader accepted")
	}
	settings := testSettings()
	settings.Mount = "/tenants/abc/"
	settings.KVVersion = ""
	p, err := New(newFake(), settings)
	if err != nil || p.settings.Mount != "tenants/abc" || p.settings.KVVersion != "2" {
		t.Fatalf("normalisation: %+v, %v", p, err)
	}
}

func TestCloseClosesTheReader(t *testing.T) {
	reader := newFake()
	p := newProvider(t, reader, nil)
	if err := p.Close(); err != nil || !reader.closed {
		t.Fatalf("Close: %v closed=%v", err, reader.closed)
	}
	var nilProvider *Provider
	if err := nilProvider.Close(); err != nil {
		t.Fatal(err)
	}
}
