// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

// Package hashicorp reads SNMP secrets from a HashiCorp Vault KV mount.
//
// One secret per device lives at a path built from path_template (by default
// the device IP) in the configured mount. The secret holds the credentials the
// device's SNMP profile needs: community for v1/v2c; username, password and
// priv_password for v3 depending on the security level. The protocol settings
// stay in the targets file.
package hashicorp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/snmp_exporter/config"

	"github.com/asama-ai-labs/mibpool/internal/credentials"
)

// Failure kinds. They decide the HTTP status and what is logged.
const (
	// KindTarget means the request cannot be turned into a secret path.
	KindTarget = "target"
	// KindNotFound means the secret, or a key the profile needs, is missing.
	KindNotFound = "not_found"
	// KindUnavailable means Vault could not be reached or answered with an error.
	KindUnavailable = "unavailable"
	// KindDenied means Vault refused the token or the policy does not allow the path.
	KindDenied = "denied"
	// KindInvalid means a key the profile needs holds a value that is not usable.
	KindInvalid = "invalid_value"
	// KindMount means the configured mount cannot be used as a KV engine, for
	// example it is another kind of secrets engine.
	KindMount = "mount"

	fieldCommunity    = "community"
	fieldUsername     = "username"
	fieldPassword     = "password"
	fieldPrivPassword = "priv_password"
)

// Error is a credential failure safe to return to clients and logs. It never
// includes a token or a secret value. Mount, Path, and Field are config values
// and key names, not secrets.
type Error struct {
	Kind string
	// Field is the request field for KindTarget, or the key name for
	// KindNotFound (a missing key) and KindInvalid.
	Field   string
	Invalid bool
	Reason  string
	Mount   string
	Path    string
	// Hint says what to check for KindDenied.
	Hint string
	// TokenInvalid is set for KindDenied when Vault says the token itself is
	// bad or expired, as opposed to a policy that does not allow the path.
	TokenInvalid bool
	// Status is the HTTP status Vault answered with, or 0 for a network error.
	Status int
}

func (e *Error) Error() string {
	if e == nil {
		return "HashiCorp Vault credential lookup failed"
	}
	switch e.Kind {
	case KindTarget:
		if e.Field == "hostname" || e.Field == "serialnumber" {
			if e.Invalid {
				return e.Field + " is not a valid path segment"
			}
			return e.Field + " is required by the path template"
		}
		return "target must be an IP address"
	case KindInvalid:
		return "HashiCorp Vault credential has an unusable value"
	default:
		return "HashiCorp Vault credential lookup failed"
	}
}

// HTTPStatus lets the HTTP handler report provider failures without a Vault branch.
func (e *Error) HTTPStatus() int {
	if e != nil && (e.Kind == KindUnavailable || e.Kind == KindDenied || e.Kind == KindMount) {
		return http.StatusServiceUnavailable
	}
	return http.StatusBadRequest
}

// Unwrap makes a missing secret continue the lookup chain.
func (e *Error) Unwrap() error {
	if e != nil && e.Kind == KindNotFound {
		return credentials.ErrNotFound
	}
	return nil
}

// LogRecord implements credentials.Loggable.
func (e *Error) LogRecord() (string, []any) {
	if e == nil {
		return "HashiCorp Vault credential lookup failed", nil
	}
	switch e.Kind {
	case KindNotFound:
		if e.Field != "" {
			return "HashiCorp Vault secret is missing a required key", []any{"mount", e.Mount, "path", e.Path, "key", e.Field}
		}
		return "HashiCorp Vault secret not found", []any{"mount", e.Mount, "path", e.Path}
	case KindUnavailable:
		attrs := []any{"mount", e.Mount}
		if e.Status != 0 {
			attrs = append(attrs, "status", e.Status)
		}
		return "HashiCorp Vault unavailable; credentials not refreshed", attrs
	case KindDenied:
		return "HashiCorp Vault denied the request", []any{"mount", e.Mount, "path", e.Path, "hint", e.Hint}
	case KindInvalid:
		return "HashiCorp Vault secret has an unusable value", []any{"mount", e.Mount, "path", e.Path, "key", e.Field, "reason", e.Reason}
	case KindMount:
		return "HashiCorp Vault mount cannot be used", []any{"mount", e.Mount, "reason", e.Reason}
	case KindTarget:
		field, problem := e.Field, "missing"
		if field == "" {
			field = "ip"
		}
		if e.Invalid || e.Field == "" {
			problem = "unusable"
		}
		return "HashiCorp Vault credential request is invalid", []any{"field", field, "problem", problem}
	default:
		return "HashiCorp Vault credential lookup failed", []any{"kind", e.Kind}
	}
}

// Settings are the merged provider settings.
type Settings struct {
	Address      string
	Mount        string
	KVVersion    string // "1", "2" or "auto"
	PathTemplate string
	DefaultPath  string
	Namespace    string
	// CACert is a path to a PEM file. Environment or flag only.
	CACert string
	// InsecureSkipVerify turns off certificate checks. Environment or flag only.
	InsecureSkipVerify bool
	Timeout            time.Duration
	Fields             Fields

	// envErr records a bad environment value found while building defaults.
	envErr string
}

// Fields maps our four credentials to the key names in the Vault secret.
type Fields struct {
	Username     string
	Password     string
	PrivPassword string
	Community    string
}

func (f Fields) name(logical string) (string, bool) {
	var key string
	switch logical {
	case fieldCommunity:
		key = f.Community
	case fieldUsername:
		key = f.Username
	case fieldPassword:
		key = f.Password
	case fieldPrivPassword:
		key = f.PrivPassword
	}
	key = strings.TrimSpace(key)
	return key, key != ""
}

// Provider returns the SNMP auth to use for one target, with the secrets read
// from Vault.
type Provider struct {
	reader   Reader
	settings Settings
	// defaultProfile is the targets-file default profile.
	defaultProfile *config.Auth
	// fileSecrets is nil when the caller did not record which fields the file set.
	fileSecrets map[*config.Auth]credentials.FileSecrets
	cache       *secretCache

	// logger reports that an old copy of a secret is in use. Nil means silent.
	logger      *slog.Logger
	staleMu     sync.Mutex
	staleLogged time.Time
}

// staleLogEvery limits how often "using an old copy" is logged.
const staleLogEvery = time.Minute

// noteStale logs, at most once a minute, that Vault is unavailable and an old
// copy of a secret was used. Without it the outage would be invisible in
// mibpool's own log while scrapes keep working.
func (p *Provider) noteStale(path string) {
	if p.logger == nil {
		return
	}
	p.staleMu.Lock()
	defer p.staleMu.Unlock()
	now := p.cache.now()
	if !p.staleLogged.IsZero() && now.Sub(p.staleLogged) < staleLogEvery {
		return
	}
	p.staleLogged = now
	p.logger.Warn("HashiCorp Vault unavailable; using the last good copy of a secret", "mount", p.settings.Mount, "path", path)
}

// New builds a provider from an open reader and validated settings.
func New(reader Reader, settings Settings) (*Provider, error) {
	if reader == nil {
		return nil, errors.New("HashiCorp Vault client is required")
	}
	mount, err := normalizeMount(settings.Mount)
	if err != nil {
		return nil, err
	}
	settings.Mount = mount
	settings.KVVersion, err = normalizeKVVersion(settings.KVVersion)
	if err != nil {
		return nil, err
	}
	settings.PathTemplate = strings.TrimSpace(settings.PathTemplate)
	if err := ValidatePathTemplate(settings.PathTemplate); err != nil {
		return nil, err
	}
	settings.DefaultPath = strings.TrimSpace(settings.DefaultPath)
	if settings.DefaultPath != "" {
		if err := ValidateDefaultPath(settings.DefaultPath); err != nil {
			return nil, err
		}
	}
	if settings.Timeout <= 0 {
		return nil, errors.New("credentials.timeout must be greater than zero")
	}
	for _, logical := range []string{fieldCommunity, fieldUsername, fieldPassword, fieldPrivPassword} {
		if _, ok := settings.Fields.name(logical); !ok {
			return nil, fmt.Errorf("credentials.hashicorp.fields.%s is invalid", logical)
		}
	}
	return &Provider{
		reader:   reader,
		settings: settings,
		cache:    newSecretCache(),
	}, nil
}

// Close releases the Vault client and clears its token.
func (p *Provider) Close() error {
	if p == nil || p.reader == nil {
		return nil
	}
	return p.reader.Close()
}

// Apply clones base and overlays the secrets its SNMP version and security
// level need. The shared profile is not modified.
func (p *Provider) Apply(ctx context.Context, subject credentials.Subject, base *config.Auth) (*config.Auth, error) {
	if base == nil {
		return nil, &Error{Kind: KindTarget}
	}
	ip, err := normalizeIP(subject.Target)
	if err != nil {
		return nil, err
	}
	devicePath, err := renderPath(p.settings.PathTemplate, pathName{
		IP: ip, Hostname: subject.Hostname, SerialNumber: subject.SerialNumber,
	}, true)
	if err != nil {
		return nil, renderError(err)
	}
	defaultPath, defaultErr := p.defaultPath()

	// missingKey remembers a key the device's own secret lacked, so the final
	// log line can name it even when later steps also find nothing.
	missingKey := ""
	auth, err := credentials.FirstAuth(ctx,
		func(ctx context.Context) (*config.Auth, error) {
			auth, err := p.overlay(ctx, devicePath, base)
			var vaultErr *Error
			if errors.As(err, &vaultErr) && vaultErr.Kind == KindNotFound && vaultErr.Field != "" {
				missingKey = vaultErr.Field
			}
			return auth, err
		},
		func(ctx context.Context) (*config.Auth, error) {
			if defaultErr != nil || defaultPath == devicePath {
				return nil, credentials.ErrNotFound
			}
			return p.overlay(ctx, defaultPath, base)
		},
		func(context.Context) (*config.Auth, error) {
			if !p.fileHasRequired(base) {
				return nil, credentials.ErrNotFound
			}
			return base, nil
		},
		func(context.Context) (*config.Auth, error) {
			alt := p.defaultProfile
			// alt must have set the secrets this target needs. A v3 default
			// profile that only set a username must not supply a community to a
			// v2 target.
			if alt == nil || alt == base || !p.fileProvidesFor(base, alt) {
				return nil, credentials.ErrNotFound
			}
			return copySecrets(base, alt), nil
		},
	)
	if errors.Is(err, credentials.ErrNotFound) {
		return nil, &Error{Kind: KindNotFound, Mount: p.settings.Mount, Path: devicePath, Field: missingKey}
	}
	return auth, err
}

func (p *Provider) defaultPath() (string, error) {
	if p.settings.DefaultPath != "" {
		return p.settings.DefaultPath, nil
	}
	return renderPath(p.settings.PathTemplate, pathName{
		IP: credentials.DefaultName, Hostname: credentials.DefaultName, SerialNumber: credentials.DefaultName,
	}, false)
}

func renderError(err error) error {
	var field *fieldError
	if errors.As(err, &field) {
		return &Error{Kind: KindTarget, Field: field.Field, Invalid: field.Invalid}
	}
	return &Error{Kind: KindUnavailable}
}

// overlay clones base with the secrets from the Vault secret at path.
func (p *Provider) overlay(ctx context.Context, path string, base *config.Auth) (*config.Auth, error) {
	needed, err := requiredFields(base)
	if err != nil {
		return nil, err
	}
	data, err := p.secret(ctx, path)
	if err != nil {
		return nil, err
	}
	cloned := *base
	cloned.Community = ""
	cloned.Username = ""
	cloned.Password = ""
	cloned.PrivPassword = ""
	// An unusable value is a broken secret: it stops the chain. Check every key
	// the profile needs for one before treating any missing key as "not found",
	// so a missing username cannot hide an unusable password and let the default
	// secret quietly take its place.
	for _, logical := range needed {
		if reason, bad := data.invalid[logical]; bad {
			key, _ := p.settings.Fields.name(logical)
			return nil, &Error{Kind: KindInvalid, Mount: p.settings.Mount, Path: path, Field: key, Reason: reason}
		}
	}
	for _, logical := range needed {
		key, _ := p.settings.Fields.name(logical)
		value, ok := data.values[logical]
		if !ok {
			return nil, &Error{Kind: KindNotFound, Mount: p.settings.Mount, Path: path, Field: key}
		}
		switch logical {
		case fieldCommunity:
			cloned.Community = config.Secret(value)
		case fieldUsername:
			cloned.Username = value
		case fieldPassword:
			cloned.Password = config.Secret(value)
		case fieldPrivPassword:
			cloned.PrivPassword = config.Secret(value)
		}
	}
	return &cloned, nil
}

func requiredFields(auth *config.Auth) ([]string, error) {
	switch auth.Version {
	case 1, 2:
		return []string{fieldCommunity}, nil
	case 3:
		switch auth.SecurityLevel {
		case "noAuthNoPriv":
			return []string{fieldUsername}, nil
		case "authNoPriv":
			return []string{fieldUsername, fieldPassword}, nil
		case "authPriv":
			return []string{fieldUsername, fieldPassword, fieldPrivPassword}, nil
		}
	}
	return nil, &Error{Kind: KindUnavailable}
}

func (p *Provider) fileHasRequired(auth *config.Auth) bool {
	return p.fileProvidesFor(auth, auth)
}

// fileProvidesFor reports whether donor set, in the targets file, every secret
// the target profile needs. With no file record, a non-empty value counts.
func (p *Provider) fileProvidesFor(target, donor *config.Auth) bool {
	if donor == nil {
		return false
	}
	needed, err := requiredFields(target)
	if err != nil {
		return false
	}
	if p == nil || p.fileSecrets == nil {
		return fieldsPresent(donor, needed)
	}
	src, ok := p.fileSecrets[donor]
	if !ok {
		return fieldsPresent(donor, needed)
	}
	for _, logical := range needed {
		if !secretMarked(src, logical) || !secretValue(donor, logical) {
			return false
		}
	}
	return true
}

func secretMarked(src credentials.FileSecrets, logical string) bool {
	switch logical {
	case fieldCommunity:
		return src.Community
	case fieldUsername:
		return src.Username
	case fieldPassword:
		return src.Password
	case fieldPrivPassword:
		return src.PrivPassword
	}
	return false
}

func secretValue(auth *config.Auth, logical string) bool {
	if auth == nil {
		return false
	}
	switch logical {
	case fieldCommunity:
		return auth.Community != ""
	case fieldUsername:
		return auth.Username != ""
	case fieldPassword:
		return auth.Password != ""
	case fieldPrivPassword:
		return auth.PrivPassword != ""
	}
	return false
}

func fieldsPresent(auth *config.Auth, needed []string) bool {
	for _, logical := range needed {
		if !secretValue(auth, logical) {
			return false
		}
	}
	return true
}

func copySecrets(base, alt *config.Auth) *config.Auth {
	needed, err := requiredFields(base)
	if err != nil {
		return base
	}
	cloned := *base
	for _, logical := range needed {
		switch logical {
		case fieldCommunity:
			cloned.Community = alt.Community
		case fieldUsername:
			cloned.Username = alt.Username
		case fieldPassword:
			cloned.Password = alt.Password
		case fieldPrivPassword:
			cloned.PrivPassword = alt.PrivPassword
		}
	}
	return &cloned
}

func normalizeKVVersion(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "2":
		return "2", nil
	case "1":
		return "1", nil
	case "auto":
		return "auto", nil
	}
	return "", errors.New("credentials.hashicorp.kv_version must be 1, 2 or auto")
}
