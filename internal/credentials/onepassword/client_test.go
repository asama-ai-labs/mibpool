// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package onepassword

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	sdk "github.com/1password/onepassword-sdk-go"
	"github.com/prometheus/snmp_exporter/config"

	"github.com/asama-ai-labs/mibpool/internal/credentials"
)

func sub(target string) credentials.Subject {
	return credentials.Subject{Target: target}
}

type fakeClient struct {
	refs  []string
	resp  sdk.ResolveAllResponse
	err   error
	calls int
}

func (f *fakeClient) ResolveAll(_ context.Context, refs []string) (sdk.ResolveAllResponse, error) {
	f.calls++
	f.refs = append([]string(nil), refs...)
	return f.resp, f.err
}

func testSettings() Settings {
	return Settings{
		Vault:        "snmp",
		ItemTemplate: "{{ip}}",
		Timeout:      time.Second,
		Fields: Fields{
			Username:     "username",
			Password:     "password",
			PrivPassword: "priv_password",
			Community:    "community",
		},
	}
}

func response(secret string) sdk.Response[sdk.ResolvedReference, sdk.ResolveReferenceError] {
	return sdk.Response[sdk.ResolvedReference, sdk.ResolveReferenceError]{
		Content: &sdk.ResolvedReference{Secret: secret},
	}
}

func responses(values map[string]string) sdk.ResolveAllResponse {
	out := sdk.ResolveAllResponse{
		IndividualResponses: map[string]sdk.Response[sdk.ResolvedReference, sdk.ResolveReferenceError]{},
	}
	for ref, secret := range values {
		out.IndividualResponses[ref] = response(secret)
	}
	return out
}

func TestNormalizeIP(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{in: "10.1.2.3", want: "10.1.2.3"},
		{in: "10.1.2.3:161", want: "10.1.2.3"},
		{in: "tcp://10.1.2.3:161", want: "10.1.2.3"},
		{in: "UDP://10.1.2.3", want: "10.1.2.3"},
		{in: "http://10.1.2.3:443/path", want: "10.1.2.3"},
		{in: "[2001:db8::1]", want: "2001:db8::1"},
		{in: "[2001:db8::1]:161", want: "2001:db8::1"},
		{in: "tcp://[2001:DB8::1]:161", want: "2001:db8::1"},
		{in: "2001:db8:0:0:0:0:0:1", want: "2001:db8::1"},
	}
	for _, tc := range tests {
		got, err := NormalizeIP(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("NormalizeIP(%q) = (%q, %v), want %q", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "switch.example", "switch.example:161", "tcp://switch.example", "not an ip"} {
		if _, err := NormalizeIP(bad); err == nil {
			t.Fatalf("NormalizeIP(%q) succeeded", bad)
		}
	}
}

func TestValidateItemTemplate(t *testing.T) {
	if err := ValidateItemTemplate("snmp-{{ip}}"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateItemTemplate("{{ip}}"); err != nil {
		t.Fatal(err)
	}
	if err := ValidateItemTemplate("{{hostname}}-{{serialnumber}}"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "   ", "{{host}}", "{{ ip }}", "op://{{ip}}/password", "{{ip"} {
		if err := ValidateItemTemplate(bad); err == nil {
			t.Fatalf("template %q was accepted", bad)
		} else if strings.Contains(err.Error(), "op://") || strings.Contains(err.Error(), "{{host}}") {
			t.Fatalf("template error leaked details: %v", err)
		}
	}
}

func TestApplyVersionsAndSecurityLevels(t *testing.T) {
	tests := []struct {
		name    string
		version int
		level   string
		want    map[string]string
		refs    int
	}{
		{name: "v1", version: 1, want: map[string]string{fieldCommunity: "op-community"}, refs: 1},
		{name: "v2", version: 2, want: map[string]string{fieldCommunity: "op-community"}, refs: 1},
		{name: "noAuth", version: 3, level: "noAuthNoPriv", want: map[string]string{fieldUsername: "op-user"}, refs: 1},
		{name: "authNoPriv", version: 3, level: "authNoPriv", want: map[string]string{fieldUsername: "op-user", fieldPassword: "op-auth"}, refs: 2},
		{name: "authPriv", version: 3, level: "authPriv", want: map[string]string{fieldUsername: "op-user", fieldPassword: "op-auth", fieldPrivPassword: "op-priv"}, refs: 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			base := &config.Auth{
				Community:     "yaml-community",
				Username:      "yaml-user",
				Password:      "yaml-auth",
				PrivPassword:  "yaml-priv",
				SecurityLevel: tc.level,
				AuthProtocol:  "SHA",
				PrivProtocol:  "AES",
				Version:       tc.version,
			}
			if tc.level == "" {
				base.SecurityLevel = "noAuthNoPriv"
			}
			values := map[string]string{}
			for logical, secret := range tc.want {
				values["op://snmp/10.9.8.7/"+fieldName(logical)] = secret
			}
			fake := &fakeClient{resp: responses(values)}
			p, err := New(fake, testSettings())
			if err != nil {
				t.Fatal(err)
			}
			got, err := p.Apply(context.Background(), sub("tcp://10.9.8.7:161"), base)
			if err != nil {
				t.Fatal(err)
			}
			if got == base {
				t.Fatal("shared auth profile was reused")
			}
			if string(base.Community) != "yaml-community" || base.Username != "yaml-user" || string(base.Password) != "yaml-auth" || string(base.PrivPassword) != "yaml-priv" {
				t.Fatalf("shared profile mutated: %+v", base)
			}
			if len(fake.refs) != tc.refs {
				t.Fatalf("refs = %#v", fake.refs)
			}
			for _, ref := range fake.refs {
				if strings.Contains(ref, "yaml-") {
					t.Fatalf("reference included yaml credential material: %s", ref)
				}
			}
			if _, ok := tc.want[fieldCommunity]; ok && string(got.Community) != "op-community" {
				t.Fatalf("community = %q", got.Community)
			}
			if _, ok := tc.want[fieldCommunity]; !ok && got.Community != "" {
				t.Fatalf("unexpected community %q", got.Community)
			}
			if _, ok := tc.want[fieldUsername]; ok && got.Username != "op-user" {
				t.Fatalf("username = %q", got.Username)
			}
			if _, ok := tc.want[fieldUsername]; !ok && got.Username != "" {
				t.Fatalf("unexpected username %q", got.Username)
			}
			if _, ok := tc.want[fieldPassword]; ok && string(got.Password) != "op-auth" {
				t.Fatalf("password = %q", got.Password)
			}
			if _, ok := tc.want[fieldPassword]; !ok && got.Password != "" {
				t.Fatalf("unexpected password %q", got.Password)
			}
			if _, ok := tc.want[fieldPrivPassword]; ok && string(got.PrivPassword) != "op-priv" {
				t.Fatalf("priv = %q", got.PrivPassword)
			}
			if _, ok := tc.want[fieldPrivPassword]; !ok && got.PrivPassword != "" {
				t.Fatalf("unexpected priv %q", got.PrivPassword)
			}
			if got.AuthProtocol != "SHA" || got.PrivProtocol != "AES" || got.Version != tc.version {
				t.Fatalf("protocol fields changed: %+v", got)
			}
			got.Community = "mutated"
			if string(base.Community) != "yaml-community" {
				t.Fatal("mutating the clone changed the shared profile")
			}
		})
	}
}

func fieldName(logical string) string {
	return logical
}

func TestApplyCustomFieldAndTemplate(t *testing.T) {
	settings := testSettings()
	settings.ItemTemplate = "pdu-{{ip}}"
	settings.Fields.Community = "snmp_community"
	fake := &fakeClient{resp: responses(map[string]string{
		"op://snmp/pdu-2001:db8::5/snmp_community": "op-community",
	})}
	p, err := New(fake, settings)
	if err != nil {
		t.Fatal(err)
	}
	base := &config.Auth{Version: 2, Community: "yaml-community", SecurityLevel: "noAuthNoPriv"}
	got, err := p.Apply(context.Background(), sub("[2001:db8::5]:161"), base)
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Community) != "op-community" {
		t.Fatalf("community = %q", got.Community)
	}
	if len(fake.refs) != 1 || fake.refs[0] != "op://snmp/pdu-2001:db8::5/snmp_community" {
		t.Fatalf("refs = %#v", fake.refs)
	}
	if string(base.Community) != "yaml-community" {
		t.Fatal("shared profile changed")
	}
}

func TestApplyFailClosed(t *testing.T) {
	base := &config.Auth{Version: 2, Community: "yaml-community"}
	sdkErr := errors.New("explode op://snmp/10.0.0.1/community hunter2")
	fake := &fakeClient{err: sdkErr}
	p, err := New(fake, testSettings())
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Apply(context.Background(), sub("10.0.0.1"), base)
	if got != nil {
		t.Fatal("returned auth after SDK failure")
	}
	var opErr *Error
	if !errors.As(err, &opErr) || opErr.Kind != KindUnavailable {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "op://") || strings.Contains(err.Error(), "yaml-community") {
		t.Fatalf("error leaked secrets: %v", err)
	}
	if string(base.Community) != "yaml-community" {
		t.Fatal("fell back to YAML credentials")
	}

	missing := &sdk.ResolveReferenceError{Type: sdk.ResolveReferenceErrorTypeVariantFieldNotFound}
	fake.err = nil
	fake.resp = sdk.ResolveAllResponse{IndividualResponses: map[string]sdk.Response[sdk.ResolvedReference, sdk.ResolveReferenceError]{
		"op://snmp/10.0.0.1/community": {Error: missing},
	}}
	got, err = p.Apply(context.Background(), sub("10.0.0.1"), base)
	if err != nil || got != base || string(got.Community) != "yaml-community" {
		t.Fatalf("yaml fallback got=(%v) err=%v", got, err)
	}
	if string(base.Community) != "yaml-community" {
		t.Fatal("shared profile changed")
	}

	emptyHost := &config.Auth{Version: 2}
	got, err = p.Apply(context.Background(), sub("10.0.0.1"), emptyHost)
	if got != nil || !errors.As(err, &opErr) || opErr.Kind != KindNotFound {
		t.Fatalf("empty secret got=(%v) err=%v", got, err)
	}
	if opErr.Vault != "snmp" || opErr.Item != "10.0.0.1" {
		t.Fatalf("not-found error missing vault/item context: %+v", opErr)
	}
}

func TestApplyFallsBackToDefaultItemThenYAMLDefault(t *testing.T) {
	fake := &fakeClient{resp: responses(map[string]string{
		"op://snmp/default/community": "default-community",
	})}
	p, err := New(fake, testSettings())
	if err != nil {
		t.Fatal(err)
	}
	base := &config.Auth{Version: 2, Community: "yaml-community"}
	got, err := p.Apply(context.Background(), sub("10.0.0.1"), base)
	if err != nil || string(got.Community) != "default-community" {
		t.Fatalf("default item got=%+v err=%v", got, err)
	}
	if string(base.Community) != "yaml-community" {
		t.Fatal("shared profile changed")
	}

	fake = &fakeClient{}
	p, err = New(fake, testSettings())
	if err != nil {
		t.Fatal(err)
	}
	host := &config.Auth{Version: 2}
	p.defaultProfile = &config.Auth{Version: 2, Community: "yaml-default"}
	got, err = p.Apply(context.Background(), sub("10.0.0.2"), host)
	if err != nil || got == host || string(got.Community) != "yaml-default" || got.Version != 2 {
		t.Fatalf("yaml default got=%+v err=%v", got, err)
	}
	if string(p.defaultProfile.Community) != "yaml-default" || host.Community != "" {
		t.Fatal("profiles were mutated")
	}
}

func TestApplyUsesConfiguredDefaultItem(t *testing.T) {
	fake := &fakeClient{resp: responses(map[string]string{
		"op://snmp/PDU shared credentials/community": "shared-community",
	})}
	settings := testSettings()
	settings.DefaultItem = "PDU shared credentials"
	p, err := New(fake, settings)
	if err != nil {
		t.Fatal(err)
	}
	base := &config.Auth{Version: 2, Community: "yaml-community"}
	got, err := p.Apply(context.Background(), sub("10.0.0.1"), base)
	if err != nil || string(got.Community) != "shared-community" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	settings.DefaultItem = "bad/title"
	if _, err := New(fake, settings); err == nil {
		t.Fatal("slash in default item was accepted")
	}
	settings.DefaultItem = "shared:prod"
	if _, err := New(fake, settings); err == nil {
		t.Fatal("colon in default item was accepted")
	}
}

func TestApplyIgnoresInheritedCommunity(t *testing.T) {
	fake := &fakeClient{}
	p, err := New(fake, testSettings())
	if err != nil {
		t.Fatal(err)
	}
	host := &config.Auth{Version: 2, Community: "public"}
	shared := &config.Auth{Version: 2, Community: "from-default-auth"}
	p.defaultProfile = shared
	p.fileSecrets = map[*config.Auth]credentials.FileSecrets{
		host:   {},
		shared: {Community: true},
	}
	got, err := p.Apply(context.Background(), sub("10.0.0.9"), host)
	if err != nil || string(got.Community) != "from-default-auth" {
		t.Fatalf("got=%+v err=%v", got, err)
	}

	p.fileSecrets[host] = credentials.FileSecrets{Community: true}
	got, err = p.Apply(context.Background(), sub("10.0.0.9"), host)
	if err != nil || got != host || string(got.Community) != "public" {
		t.Fatalf("explicit public got=%+v err=%v", got, err)
	}
}

func TestApplyDoesNotCopyInheritedCommunityFromOtherProfile(t *testing.T) {
	p, err := New(&fakeClient{}, testSettings())
	if err != nil {
		t.Fatal(err)
	}
	host := &config.Auth{Version: 2, Community: "public"}
	alt := &config.Auth{
		Version: 3, SecurityLevel: "noAuthNoPriv",
		Username: "snmpuser", Community: "public",
	}
	p.defaultProfile = alt
	p.fileSecrets = map[*config.Auth]credentials.FileSecrets{
		host: {},
		alt:  {Username: true},
	}
	_, err = p.Apply(context.Background(), sub("10.0.0.10"), host)
	var opErr *Error
	if !errors.As(err, &opErr) || opErr.Kind != KindNotFound {
		t.Fatalf("err %v", err)
	}
}

func TestApplyDoesNotResolveUnneededFields(t *testing.T) {
	fake := &fakeClient{resp: responses(map[string]string{
		"op://snmp/10.0.0.4/username": "op-user",
	})}
	p, err := New(fake, testSettings())
	if err != nil {
		t.Fatal(err)
	}
	base := &config.Auth{
		Version:       3,
		SecurityLevel: "noAuthNoPriv",
		Username:      "yaml-user",
		Password:      "yaml-auth",
		PrivPassword:  "yaml-priv",
		Community:     "yaml-community",
	}
	got, err := p.Apply(context.Background(), sub("10.0.0.4"), base)
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.refs) != 1 || !strings.HasSuffix(fake.refs[0], "/username") {
		t.Fatalf("refs = %#v", fake.refs)
	}
	if got.Username != "op-user" || got.Password != "" || got.PrivPassword != "" || got.Community != "" {
		t.Fatalf("overlay = %+v", got)
	}
}

func TestTimeoutDoesNotCancelSDKCall(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{})
	fake := &blockingClient{entered: entered, release: release}
	settings := testSettings()
	settings.Timeout = 40 * time.Millisecond
	p, err := New(fake, settings)
	if err != nil {
		t.Fatal(err)
	}
	base := &config.Auth{Version: 2, Community: "yaml-community"}
	done := make(chan error, 1)
	go func() {
		_, err := p.Apply(context.Background(), sub("10.0.0.1"), base)
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("resolver was not called")
	}
	if fake.hasDeadline || fake.sawDone {
		t.Fatal("sdk context can be cancelled")
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected timeout")
		}
	case <-time.After(time.Second):
		t.Fatal("lookup did not return on timeout")
	}
	close(release)
}

type blockingClient struct {
	entered     chan struct{}
	release     chan struct{}
	hasDeadline bool
	sawDone     bool
}

func (b *blockingClient) ResolveAll(ctx context.Context, _ []string) (sdk.ResolveAllResponse, error) {
	if _, ok := ctx.Deadline(); ok {
		b.hasDeadline = true
	}
	b.sawDone = ctx.Err() != nil
	close(b.entered)
	<-b.release
	return sdk.ResolveAllResponse{}, nil
}

func TestApplyHostnameAndSerial(t *testing.T) {
	settings := testSettings()
	settings.ItemTemplate = "{{hostname}}-{{serialnumber}}"
	fake := &fakeClient{resp: responses(map[string]string{
		"op://snmp/node-a-SN1/community": "op-community",
	})}
	p, err := New(fake, settings)
	if err != nil {
		t.Fatal(err)
	}
	base := &config.Auth{Version: 2, Community: "yaml-community"}
	got, err := p.Apply(context.Background(), credentials.Subject{
		Target: "10.0.0.1", Hostname: "node-a", SerialNumber: "SN1",
	}, base)
	if err != nil || string(got.Community) != "op-community" {
		t.Fatalf("got=%+v err=%v refs=%v", got, err, fake.refs)
	}

	fake.refs = nil
	_, err = p.Apply(context.Background(), credentials.Subject{Target: "10.0.0.1", SerialNumber: "SN1"}, base)
	if err == nil || err.Error() != "hostname is required by the item template" || fake.refs != nil {
		t.Fatalf("err=%v refs=%v", err, fake.refs)
	}
	if strings.Contains(err.Error(), "SN1") {
		t.Fatalf("value leaked: %v", err)
	}
}

func TestApplyCachesAndRetries(t *testing.T) {
	fake := &fakeClient{resp: responses(map[string]string{
		"op://snmp/10.0.0.1/community": "op-community",
	})}
	p, err := New(fake, testSettings())
	if err != nil {
		t.Fatal(err)
	}
	base := &config.Auth{Version: 2, Community: "yaml-community"}
	if _, err := p.Apply(context.Background(), sub("10.0.0.1"), base); err != nil {
		t.Fatal(err)
	}
	fake.err = errors.New("module is closed")
	got, err := p.Apply(context.Background(), sub("10.0.0.1"), base)
	if err != nil || string(got.Community) != "op-community" || fake.calls != 1 {
		t.Fatalf("cache got=%v err=%v calls=%d", got, err, fake.calls)
	}

	for key, ent := range p.cache {
		ent.expires = time.Now().Add(-time.Second)
		p.cache[key] = ent
	}
	got, err = p.Apply(context.Background(), sub("10.0.0.1"), base)
	if err != nil || string(got.Community) != "op-community" {
		t.Fatalf("stale got=%v err=%v", got, err)
	}
	if fake.calls != 4 {
		t.Fatalf("calls = %d, want 4", fake.calls)
	}
	if string(base.Community) != "yaml-community" {
		t.Fatal("fell back to YAML credentials")
	}
}

func TestApplyRetriesThenSucceeds(t *testing.T) {
	fake := &flakyClient{fail: 2, resp: responses(map[string]string{
		"op://snmp/10.0.0.1/community": "op-community",
	})}
	p, err := New(fake, testSettings())
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Apply(context.Background(), sub("10.0.0.1"), &config.Auth{Version: 2})
	if err != nil || string(got.Community) != "op-community" || fake.calls != 3 {
		t.Fatalf("got=%v err=%v calls=%d", got, err, fake.calls)
	}
}

type flakyClient struct {
	fail  int
	calls int
	resp  sdk.ResolveAllResponse
}

func (f *flakyClient) ResolveAll(context.Context, []string) (sdk.ResolveAllResponse, error) {
	f.calls++
	if f.calls <= f.fail {
		return sdk.ResolveAllResponse{}, errors.New("temporary")
	}
	return f.resp, nil
}
