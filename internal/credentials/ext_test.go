// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package credentials_test

import (
	"context"
	"strings"
	"testing"
	"time"

	kingpin "github.com/alecthomas/kingpin/v2"
	"github.com/prometheus/snmp_exporter/config"
	"go.yaml.in/yaml/v2"

	"github.com/asama-ai-labs/mibpool/internal/credentials"
	_ "github.com/asama-ai-labs/mibpool/internal/credentials/hashicorp"
	"github.com/asama-ai-labs/mibpool/internal/credentials/onepassword"

	_ "github.com/asama-ai-labs/mibpool/internal/credentials/yaml"
)

func TestRegisteredProviders(t *testing.T) {
	for _, name := range []string{credentials.NameYAML, credentials.NameOnePassword, credentials.NameHashicorp} {
		if !credentials.Known(name) {
			t.Fatalf("provider %s is not registered", name)
		}
	}
}

func TestProviderFlagHelpListsEveryProvider(t *testing.T) {
	app := kingpin.New("mibpool-test", "")
	credentials.AddFlags(app)
	var help strings.Builder
	app.UsageWriter(&help)
	app.Usage([]string{})
	for _, name := range []string{credentials.NameYAML, credentials.NameOnePassword, credentials.NameHashicorp} {
		if !strings.Contains(help.String(), name) {
			t.Errorf("--help does not mention %s", name)
		}
	}
}

func TestYAMLProviderKeepsSharedProfile(t *testing.T) {
	sel, err := credentials.Resolve(credentials.Raw{}, credentials.Overrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := credentials.Open(context.Background(), sel, credentials.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	base := &config.Auth{Version: 2, Community: "public"}
	got, err := provider.Apply(context.Background(), credentials.Subject{Target: "10.0.0.8"}, base)
	if err != nil {
		t.Fatal(err)
	}
	if got != base {
		t.Fatal("yaml provider cloned the shared profile")
	}
}

func TestThrowawayProviderNeedsNoCoreEdits(t *testing.T) {
	const name = "example"
	if credentials.Known(name) {
		t.Fatal("example is built in")
	}
	credentials.Register(credentials.Spec{
		Name:       name,
		Selectable: true,
		Defaults:   func() any { return &exampleSettings{Bucket: "default-bucket"} },
		Merge: func(settings any, value any) error {
			dst := settings.(*exampleSettings)
			nested, _ := value.(yaml.MapSlice)
			for _, item := range nested {
				if item.Key == "bucket" {
					dst.Bucket, _ = item.Value.(string)
				}
			}
			return nil
		},
		CheckKeys: func(value any) error {
			nested, _ := value.(yaml.MapSlice)
			for _, item := range nested {
				key, _ := item.Key.(string)
				if key != "bucket" {
					t.Errorf("unexpected key %q", key)
				}
			}
			return nil
		},
		RegisterFlags: func(app *kingpin.Application) func() map[string]string {
			bucket := app.Flag("credentials.example.bucket", "Example bucket.").String()
			return func() map[string]string { return map[string]string{"bucket": *bucket} }
		},
		ApplyOverrides: func(settings any, values map[string]string) {
			if v := strings.TrimSpace(values["bucket"]); v != "" {
				settings.(*exampleSettings).Bucket = v
			}
		},
		Open: func(context.Context, any, credentials.Deps) (credentials.Provider, error) {
			return exampleProvider{}, nil
		},
	})

	raw := rawCreds(t, `
credentials:
  provider: example
  example:
    bucket: from-yaml
`)
	sel, err := credentials.Resolve(raw, credentials.Overrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sel.Name != name || sel.Settings(name).(*exampleSettings).Bucket != "from-yaml" {
		t.Fatalf("yaml settings = %+v", sel.Settings(name))
	}

	app := kingpin.New("mibpool-test", "")
	flags := credentials.AddFlags(app)
	if _, err := app.Parse([]string{"--credentials.provider=example", "--credentials.example.bucket=from-cli"}); err != nil {
		t.Fatal(err)
	}
	sel, err = credentials.Resolve(raw, flags.Overrides(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if sel.Settings(name).(*exampleSettings).Bucket != "from-cli" {
		t.Fatalf("cli settings = %+v", sel.Settings(name))
	}
	provider, err := credentials.Open(context.Background(), sel, credentials.Deps{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := provider.Apply(context.Background(), credentials.Subject{Target: "10.0.0.1"}, &config.Auth{})
	if err != nil || got.Username != "example" {
		t.Fatalf("apply = (%+v, %v)", got, err)
	}
	if sel.Timeout != 5*time.Second {
		t.Fatalf("timeout = %s", sel.Timeout)
	}
}

func TestOpenRunsStartup(t *testing.T) {
	const name = "checked"
	credentials.Register(credentials.Spec{
		Name:       name,
		Selectable: true,
		Startup: func(any, credentials.Deps) error {
			return errString("startup failed")
		},
		Open: func(context.Context, any, credentials.Deps) (credentials.Provider, error) {
			t.Fatal("open ran after startup failure")
			return nil, nil
		},
	})
	sel, err := credentials.Resolve(rawCreds(t, "credentials:\n  provider: checked\n"), credentials.Overrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = credentials.Open(context.Background(), sel, credentials.Deps{})
	if err == nil || err.Error() != "startup failed" {
		t.Fatalf("err %v", err)
	}
}

func TestOnePasswordDialFailureIsRedacted(t *testing.T) {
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
			return nil, errString("rejected " + token + " op://snmp/10.0.0.1/password")
		}),
	})
	if err == nil || strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "op://") {
		t.Fatalf("error = %v", err)
	}
}

type exampleSettings struct {
	Bucket string
}

type exampleProvider struct{}

func (exampleProvider) Apply(context.Context, credentials.Subject, *config.Auth) (*config.Auth, error) {
	return &config.Auth{Username: "example"}, nil
}

type errString string

func (e errString) Error() string { return string(e) }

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
