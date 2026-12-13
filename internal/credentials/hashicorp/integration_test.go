// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package hashicorp

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/asama-ai-labs/mibpool/internal/credentials"
)

// These tests run the provider against a real Vault. They are skipped unless
// MIBPOOL_TEST_VAULT_ADDR and MIBPOOL_TEST_VAULT_TOKEN are set.
//
// They expect the lab layout described in docs/credentials/hashicorp-vault.md
// ("Try it locally"): KV v2 mount snmp/, KV v1 mount snmp1/, KV v2 mount
// tenants/abc/, and these secrets under snmp/:
//
//	10.0.0.5  community
//	10.0.0.6  username, password, priv_password
//	10.0.0.7  community stored as the number 1234
//	10.0.0.8  community stored as a boolean
//	10.0.0.9  username only
//	10.0.0.10 deleted
//	default   community
//	2001:db8::1  community
//	abc@gmail.com/10.0.0.6 and xyz@gmail.com/10.0.0.6  username, password, priv_password
//
// MIBPOOL_TEST_VAULT_TENANT_TOKEN, if set, is a token whose policy covers only
// snmp/data/abc@gmail.com/*.
func realVault(t *testing.T, mutate func(*Settings)) *Provider {
	t.Helper()
	addr, token := os.Getenv("MIBPOOL_TEST_VAULT_ADDR"), os.Getenv("MIBPOOL_TEST_VAULT_TOKEN")
	return realVaultWith(t, addr, token, mutate)
}

func realVaultWith(t *testing.T, addr, token string, mutate func(*Settings)) *Provider {
	t.Helper()
	if addr == "" || token == "" {
		t.Skip("set MIBPOOL_TEST_VAULT_ADDR and MIBPOOL_TEST_VAULT_TOKEN to run against a real Vault")
	}
	clearVaultEnv(t)
	settings := testSettings()
	settings.Address = addr
	settings.Timeout = 3 * time.Second
	if mutate != nil {
		mutate(&settings)
	}
	reader, err := dialSDK(context.Background(), settings, token)
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(reader, settings)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p
}

func TestRealVaultReads(t *testing.T) {
	for _, kv := range []string{"2", "auto"} {
		t.Run("kv_version="+kv, func(t *testing.T) {
			p := realVault(t, func(s *Settings) { s.KVVersion = kv })
			ctx := context.Background()

			got, err := p.Apply(ctx, sub("10.0.0.5"), v2c)
			if err != nil || got.Community != "lab-community" {
				t.Fatalf("v2c: %+v, %v", got, err)
			}
			got, err = p.Apply(ctx, sub("10.0.0.6"), v3AuthPriv)
			if err != nil || got.Username != "labuser" || got.Password != "lab-auth-pass" || got.PrivPassword != "lab-priv-pass" {
				t.Fatalf("v3 authPriv: %+v, %v", got, err)
			}
			// Numbers Vault kept exactly are text; the rest must be stored as text.
			got, err = p.Apply(ctx, sub("10.0.0.7"), v2c)
			if err != nil || got.Community != "1234" {
				t.Fatalf("numeric community: %+v, %v", got, err)
			}
			_, err = p.Apply(ctx, sub("10.0.0.8"), v2c)
			if e := vaultError(t, err); e.Kind != KindInvalid || e.Field != "community" {
				t.Fatalf("boolean community: %+v", e)
			}
			// 10.0.0.9 has only a username: enough for noAuthNoPriv, not authPriv.
			if got, err = p.Apply(ctx, sub("10.0.0.9"), v3NoAuth); err != nil || got.Username != "onlyuser" {
				t.Fatalf("username only, noAuthNoPriv: %+v, %v", got, err)
			}
			_, err = p.Apply(ctx, sub("10.0.0.9"), v3AuthPriv)
			if e := vaultError(t, err); e.Kind != KindNotFound || e.Field != "password" {
				t.Fatalf("username only, authPriv: %+v", e)
			}
			// A deleted secret reads as not found, so the default secret applies.
			got, err = p.Apply(ctx, sub("10.0.0.10"), v2c)
			if err != nil || got.Community != "default-community" {
				t.Fatalf("deleted secret falls back to default: %+v, %v", got, err)
			}
			got, err = p.Apply(ctx, sub("10.9.9.9"), v2c)
			if err != nil || got.Community != "default-community" {
				t.Fatalf("no secret falls back to default: %+v, %v", got, err)
			}
			// IPv6: any spelling reaches the canonical path.
			got, err = p.Apply(ctx, sub("[2001:0DB8:0:0:0:0:0:1]:161"), v2c)
			if err != nil || got.Community != "v6-community" {
				t.Fatalf("ipv6: %+v, %v", got, err)
			}
		})
	}
}

func TestRealVaultOtherMounts(t *testing.T) {
	t.Run("KV v1 with auto", func(t *testing.T) {
		p := realVault(t, func(s *Settings) { s.Mount, s.KVVersion = "snmp1", "auto" })
		got, err := p.Apply(context.Background(), sub("10.0.0.5"), v2c)
		if err != nil || got.Community != "kv1-community" {
			t.Fatalf("%+v, %v", got, err)
		}
	})
	t.Run("KV v1 with explicit version", func(t *testing.T) {
		p := realVault(t, func(s *Settings) { s.Mount, s.KVVersion = "snmp1", "1" })
		if got, err := p.Apply(context.Background(), sub("10.0.0.5"), v2c); err != nil || got.Community != "kv1-community" {
			t.Fatalf("%+v, %v", got, err)
		}
	})
	t.Run("mount name with a slash", func(t *testing.T) {
		p := realVault(t, func(s *Settings) { s.Mount, s.KVVersion = "tenants/abc", "auto" })
		got, err := p.Apply(context.Background(), sub("10.0.0.5"), v2c)
		if err != nil || got.Community != "nested-mount" {
			t.Fatalf("%+v, %v", got, err)
		}
	})
	t.Run("wrong kv_version reads nothing", func(t *testing.T) {
		p := realVault(t, func(s *Settings) { s.Mount, s.KVVersion = "snmp1", "2" })
		_, err := p.Apply(context.Background(), sub("10.0.0.5"), v2c)
		if err == nil {
			t.Fatal("a v2 read of a v1 mount succeeded")
		}
	})
}

func TestRealVaultTenantFolders(t *testing.T) {
	p := realVault(t, func(s *Settings) { s.PathTemplate = "abc@gmail.com/{{ip}}" })
	got, err := p.Apply(context.Background(), sub("10.0.0.6"), v3AuthPriv)
	if err != nil || got.Username != "abcuser" || got.Password != "abc-auth" {
		t.Fatalf("%+v, %v", got, err)
	}

	// A hostname that tries to leave the folder never reaches Vault.
	p = realVault(t, func(s *Settings) { s.PathTemplate = "abc@gmail.com/{{hostname}}" })
	_, err = p.Apply(context.Background(), credentials.Subject{Target: "10.0.0.6", Hostname: "../xyz@gmail.com/10.0.0.6"}, v3AuthPriv)
	if e := vaultError(t, err); e.Kind != KindTarget || !e.Invalid {
		t.Fatalf("traversal: %+v", e)
	}
}

func TestRealVaultTenantTokenIsConfinedByPolicy(t *testing.T) {
	addr, tenantToken := os.Getenv("MIBPOOL_TEST_VAULT_ADDR"), os.Getenv("MIBPOOL_TEST_VAULT_TENANT_TOKEN")
	if tenantToken == "" {
		t.Skip("set MIBPOOL_TEST_VAULT_TENANT_TOKEN to test a narrow tenant policy")
	}
	own := realVaultWith(t, addr, tenantToken, func(s *Settings) { s.PathTemplate = "abc@gmail.com/{{ip}}"; s.KVVersion = "auto" })
	if got, err := own.Apply(context.Background(), sub("10.0.0.6"), v3AuthPriv); err != nil || got.Username != "abcuser" {
		t.Fatalf("own folder: %+v, %v", got, err)
	}
	other := realVaultWith(t, addr, tenantToken, func(s *Settings) { s.PathTemplate = "xyz@gmail.com/{{ip}}" })
	_, err := other.Apply(context.Background(), sub("10.0.0.6"), v3AuthPriv)
	if e := vaultError(t, err); e.Kind != KindDenied || e.HTTPStatus() != 503 {
		t.Fatalf("other tenant's folder: %+v", e)
	}
	// A missing secret in the tenant's own folder is still "not found", not "denied".
	_, err = own.Apply(context.Background(), sub("10.9.9.9"), v3AuthPriv)
	if e := vaultError(t, err); e.Kind != KindNotFound {
		t.Fatalf("missing in own folder: %+v", e)
	}
}

func TestRealVaultRejectedToken(t *testing.T) {
	addr := os.Getenv("MIBPOOL_TEST_VAULT_ADDR")
	p := realVaultWith(t, addr, "hvs.not-a-real-token", nil)
	_, err := p.Apply(context.Background(), sub("10.0.0.5"), v2c)
	if e := vaultError(t, err); e.Kind != KindDenied || !strings.Contains(e.Hint, "invalid or expired") {
		t.Fatalf("err = %+v", e)
	}
	logs := &logs{}
	err = p.startupChecks(context.Background(), logs.logger())
	if err == nil || !strings.Contains(err.Error(), "rejected VAULT_TOKEN") || strings.Contains(err.Error(), "not-a-real-token") {
		t.Fatalf("startup err = %v", err)
	}
}

func TestRealVaultStartupChecks(t *testing.T) {
	p := realVault(t, nil)
	l := &logs{}
	if err := p.startupChecks(context.Background(), l.logger()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(l.String(), "token checked") || !strings.Contains(l.String(), "plain HTTP") && strings.HasPrefix(p.settings.Address, "http://") {
		t.Fatalf("log = %s", l.String())
	}
	wrong := realVault(t, func(s *Settings) { s.Mount, s.KVVersion = "snmp1", "2" })
	if err := wrong.startupChecks(context.Background(), l.logger()); err == nil || !strings.Contains(err.Error(), "KV version 1") {
		t.Fatalf("a mismatched kv_version must fail startup: %v", err)
	}
	missing := realVault(t, func(s *Settings) { s.Mount, s.KVVersion = "no-such-mount", "auto" })
	err := missing.startupChecks(context.Background(), l.logger())
	if err == nil || !strings.Contains(err.Error(), "cannot determine the KV version") {
		t.Fatalf("an unknown mount under auto must fail startup: %v", err)
	}
	var vaultErr *Error
	if errors.As(err, &vaultErr) {
		t.Fatalf("startup errors are plain errors: %v", err)
	}
}
