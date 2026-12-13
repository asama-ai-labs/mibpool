// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

// Package credentials selects an SNMP credential provider.
//
// A provider lives in its own package and registers a Spec from init.
// The scrape path only calls Provider.Apply.
package credentials

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	kingpin "github.com/alecthomas/kingpin/v2"
	"github.com/prometheus/snmp_exporter/config"
)

const (
	// NameYAML reads SNMP secrets from the targets file.
	NameYAML = "yaml"
	// NameOnePassword reads them from a 1Password item named by target IP.
	NameOnePassword = "onepassword"
	// NameHashicorp reads them from a HashiCorp Vault KV secret named by target IP.
	NameHashicorp = "hashicorp"
)

// Loggable is implemented by a provider failure that can describe itself for
// the server log. The message and attributes must never contain a token or a
// secret value. The HTTP handler logs any provider failure through this
// interface and does not branch on the backend.
type Loggable interface {
	LogRecord() (message string, attrs []any)
}

// Subject identifies one scrape. Target is the device address. Hostname and
// SerialNumber come from the request query and are used only when the item
// template contains {{hostname}} or {{serialnumber}}.
type Subject struct {
	Target       string
	Hostname     string
	SerialNumber string
}

// Provider returns the SNMP auth to use for one target.
// The YAML provider returns the shared profile. A remote provider clones it
// and fills the secrets that profile requires.
type Provider interface {
	Apply(ctx context.Context, subject Subject, base *config.Auth) (*config.Auth, error)
}

// FileSecrets says which secret fields a profile set in the targets file.
// An unset field keeps the SNMP library default and is not a configured secret.
type FileSecrets struct {
	Community    bool
	Username     bool
	Password     bool
	PrivPassword bool
}

// Deps is the startup context passed to every provider factory.
type Deps struct {
	Auths map[string]*config.Auth
	// DefaultAuth is the targets-file default profile. A remote provider uses its
	// secrets when the host profile has none.
	DefaultAuth *config.Auth
	// Secrets records which secret fields each profile set in the targets file.
	// A nil map means every non-empty secret counts as configured.
	Secrets map[*config.Auth]FileSecrets
	// Hook is an optional test dialer. Only the provider that recognizes it uses it.
	Hook any
	// Logger receives startup messages from a provider, such as a token expiry
	// warning. Nil means slog.Default().
	Logger *slog.Logger
}

// Spec is everything the core needs to load one provider.
type Spec struct {
	Name       string
	Selectable bool
	Default    bool
	Defaults   func() any
	// Merge copies the provider's YAML value onto settings.
	Merge func(settings any, value any) error
	// CheckKeys rejects unknown keys in that YAML value.
	CheckKeys func(value any) error
	// RegisterFlags adds the provider's CLI flags and returns their values.
	RegisterFlags func(app *kingpin.Application) func() map[string]string
	// ApplyOverrides copies non-empty CLI values onto settings.
	ApplyOverrides func(settings any, values map[string]string)
	Validate       func(settings any, timeout time.Duration, deps Deps) error
	// Startup preflights this provider before Open builds it.
	Startup func(settings any, deps Deps) error
	Open    func(ctx context.Context, settings any, deps Deps) (Provider, error)
}

var (
	mu    sync.RWMutex
	specs = map[string]Spec{}
)

// Register adds a provider. Registration happens from init.
func Register(spec Spec) {
	mu.Lock()
	defer mu.Unlock()
	if spec.Name == "" || spec.Open == nil {
		panic("credential provider spec is incomplete")
	}
	if _, exists := specs[spec.Name]; exists {
		panic("credential provider already registered: " + spec.Name)
	}
	specs[spec.Name] = spec
}

// Known reports whether name was registered.
func Known(name string) bool {
	_, ok := specByName(name)
	return ok
}

func specByName(name string) (Spec, bool) {
	mu.RLock()
	defer mu.RUnlock()
	spec, ok := specs[name]
	return spec, ok
}

func allSpecs() []Spec {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Spec, 0, len(specs))
	for _, spec := range specs {
		out = append(out, spec)
	}
	return out
}

// Open builds the provider named by the selection.
func Open(ctx context.Context, sel Selection, deps Deps) (Provider, error) {
	spec, ok := specByName(sel.Name)
	if !ok {
		return nil, fmt.Errorf("unknown credential provider %q", sel.Name)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if spec.Startup != nil {
		if err := spec.Startup(sel.values[sel.Name], deps); err != nil {
			return nil, err
		}
	}
	return spec.Open(ctx, sel.values[sel.Name], deps)
}
