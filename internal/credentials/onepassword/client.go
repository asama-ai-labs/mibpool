// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package onepassword

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	sdk "github.com/1password/onepassword-sdk-go"
	"github.com/asama-ai-labs/mibpool/internal/credentials"
	"github.com/prometheus/snmp_exporter/config"
)

const (
	secretCacheTTL = 5 * time.Minute
	lookupAttempts = 3
)

const (
	KindTarget      = "target"
	KindNotFound    = "not_found"
	KindUnavailable = "unavailable"

	fieldCommunity    = "community"
	fieldUsername     = "username"
	fieldPassword     = "password"
	fieldPrivPassword = "priv_password"
)

// Error is a credential failure safe to return to clients and logs.
// It never includes a token, secret value, or secret reference.
// Vault and Item identify the missed lookup in logs; neither is a secret.
type Error struct {
	Kind    string
	Field   string
	Invalid bool
	Vault   string
	Item    string
}

func (e *Error) Error() string {
	if e != nil && (e.Field == "hostname" || e.Field == "serialnumber") {
		if e.Invalid {
			return e.Field + " is not a valid item name"
		}
		return e.Field + " is required by the item template"
	}
	switch e.Kind {
	case KindTarget:
		return "target must be an IP address"
	case KindNotFound:
		return "1Password credential lookup failed"
	case KindUnavailable:
		return "1Password credential lookup failed"
	default:
		return "1Password credential lookup failed"
	}
}

// LogRecord implements credentials.Loggable. Vault and Item are config values,
// not secrets; no token or secret value is ever included.
func (e *Error) LogRecord() (string, []any) {
	if e == nil {
		return "1Password credential lookup failed", nil
	}
	switch e.Kind {
	case KindNotFound:
		return "1Password item not found in vault", []any{"vault", e.Vault, "item", e.Item}
	case KindUnavailable:
		return "1Password unavailable; credentials not refreshed", nil
	default:
		return "1Password credential lookup failed", []any{"kind", e.Kind}
	}
}

// HTTPStatus lets the HTTP handler report provider failures without a 1Password branch.
func (e *Error) HTTPStatus() int {
	if e != nil && e.Kind == KindUnavailable {
		return http.StatusServiceUnavailable
	}
	return http.StatusBadRequest
}

func (e *Error) Unwrap() error {
	if e != nil && e.Kind == KindNotFound {
		return credentials.ErrNotFound
	}
	return nil
}

type Settings struct {
	Vault        string
	ItemTemplate string
	DefaultItem  string
	Timeout      time.Duration
	Fields       Fields
}

type Fields struct {
	Username     string
	Password     string
	PrivPassword string
	Community    string
}

// SecretClient is the subset of the 1Password SDK used to bulk-resolve secrets.
type SecretClient interface {
	ResolveAll(ctx context.Context, secretReferences []string) (sdk.ResolveAllResponse, error)
}

type Provider struct {
	client         SecretClient
	settings       Settings
	defaultProfile *config.Auth
	// fileSecrets is nil when the caller did not record which fields the file set.
	fileSecrets map[*config.Auth]credentials.FileSecrets
	// sdkGate allows one detached SDK call. The WASM module runs one call at a
	// time, and a timed-out call keeps running until it finishes.
	sdkGate chan struct{}

	mu       sync.Mutex
	cache    map[string]cachedSecrets
	inflight map[string]*secretCall
}

type cachedSecrets struct {
	values  map[string]string
	expires time.Time
}

type secretCall struct {
	done chan struct{}
	vals map[string]string
	err  error
}

func New(client SecretClient, settings Settings) (*Provider, error) {
	if client == nil {
		return nil, errors.New("1Password client is required")
	}
	if err := ValidateItemTemplate(settings.ItemTemplate); err != nil {
		return nil, err
	}
	if settings.DefaultItem != "" {
		if err := validItemTitle(strings.TrimSpace(settings.DefaultItem)); err != nil {
			return nil, fmt.Errorf("credentials.onepassword.default_item is invalid")
		}
		settings.DefaultItem = strings.TrimSpace(settings.DefaultItem)
	}
	if settings.Timeout <= 0 {
		return nil, errors.New("credentials.timeout must be greater than zero")
	}
	return &Provider{
		client:   client,
		settings: settings,
		cache:    map[string]cachedSecrets{},
		inflight: map[string]*secretCall{},
		sdkGate:  make(chan struct{}, 1),
	}, nil
}

// Apply clones base and overlays the credentials required by its SNMP
// version and security level. The shared profile is not modified.
func (p *Provider) Apply(ctx context.Context, subject credentials.Subject, base *config.Auth) (*config.Auth, error) {
	if base == nil {
		return nil, &Error{Kind: KindTarget}
	}
	ip, err := NormalizeIP(subject.Target)
	if err != nil {
		return nil, err
	}
	item, err := renderItem(p.settings.ItemTemplate, itemName{
		IP: ip, Hostname: subject.Hostname, SerialNumber: subject.SerialNumber,
	}, true)
	if err != nil {
		return nil, renderError(err)
	}
	defaultItem, defaultErr := defaultItemTitle(p.settings)
	auth, err := credentials.FirstAuth(ctx,
		func(ctx context.Context) (*config.Auth, error) {
			return p.overlay(ctx, item, base)
		},
		func(ctx context.Context) (*config.Auth, error) {
			if defaultErr != nil || defaultItem == item {
				return nil, credentials.ErrNotFound
			}
			return p.overlay(ctx, defaultItem, base)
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
			// profile that only set a username must not supply community "public"
			// to a v2 target.
			if alt == nil || alt == base || !p.fileProvidesFor(base, alt) {
				return nil, credentials.ErrNotFound
			}
			return copySecrets(base, alt), nil
		},
	)
	if errors.Is(err, credentials.ErrNotFound) {
		// Context for the "item not found" log: the primary item is what the
		// scrape asked for; vault and item names are config values, not secrets.
		out := &Error{Kind: KindNotFound, Vault: p.settings.Vault, Item: item}
		return nil, out
	}
	return auth, err
}

func (p *Provider) overlay(ctx context.Context, item string, base *config.Auth) (*config.Auth, error) {
	needed, err := requiredFields(base)
	if err != nil {
		return nil, err
	}
	logicalToRef := make(map[string]string, len(needed))
	refs := make([]string, 0, len(needed))
	seen := map[string]struct{}{}
	for _, logical := range needed {
		fieldName, ok := p.settings.Fields.name(logical)
		if !ok || strings.ContainsAny(fieldName, "/\\\n\r\t") {
			return nil, &Error{Kind: KindUnavailable}
		}
		ref, err := secretReference(p.settings.Vault, item, fieldName)
		if err != nil {
			return nil, &Error{Kind: KindUnavailable}
		}
		logicalToRef[logical] = ref
		if _, ok := seen[ref]; ok {
			continue
		}
		seen[ref] = struct{}{}
		refs = append(refs, ref)
	}

	values, err := p.secrets(ctx, logicalToRef, refs)
	if err != nil {
		return nil, err
	}

	cloned := *base
	cloned.Community = ""
	cloned.Username = ""
	cloned.Password = ""
	cloned.PrivPassword = ""
	for logical, value := range values {
		switch logical {
		case fieldCommunity:
			cloned.Community = config.Secret(value)
		case fieldUsername:
			cloned.Username = value
		case fieldPassword:
			cloned.Password = config.Secret(value)
		case fieldPrivPassword:
			cloned.PrivPassword = config.Secret(value)
		default:
			return nil, &Error{Kind: KindUnavailable}
		}
	}
	return &cloned, nil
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
	default:
		return false
	}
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
	default:
		return false
	}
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

func (f Fields) name(logical string) (string, bool) {
	switch logical {
	case fieldCommunity:
		return strings.TrimSpace(f.Community), strings.TrimSpace(f.Community) != ""
	case fieldUsername:
		return strings.TrimSpace(f.Username), strings.TrimSpace(f.Username) != ""
	case fieldPassword:
		return strings.TrimSpace(f.Password), strings.TrimSpace(f.Password) != ""
	case fieldPrivPassword:
		return strings.TrimSpace(f.PrivPassword), strings.TrimSpace(f.PrivPassword) != ""
	default:
		return "", false
	}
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
		default:
			return nil, &Error{Kind: KindUnavailable}
		}
	default:
		return nil, &Error{Kind: KindUnavailable}
	}
}

func isNotFound(kind sdk.ResolveReferenceErrorTypes) bool {
	switch kind {
	case sdk.ResolveReferenceErrorTypeVariantFieldNotFound,
		sdk.ResolveReferenceErrorTypeVariantItemNotFound,
		sdk.ResolveReferenceErrorTypeVariantVaultNotFound,
		sdk.ResolveReferenceErrorTypeVariantNoMatchingSections:
		return true
	default:
		return false
	}
}

func defaultItemTitle(settings Settings) (string, error) {
	title := strings.TrimSpace(settings.DefaultItem)
	if title != "" {
		if err := validItemTitle(title); err != nil {
			return "", err
		}
		return title, nil
	}
	return renderItem(settings.ItemTemplate, itemName{
		IP: credentials.DefaultName, Hostname: credentials.DefaultName, SerialNumber: credentials.DefaultName,
	}, false)
}

func validItemTitle(value string) error {
	if strings.TrimSpace(value) == "" || strings.TrimSpace(value) != value {
		return fmt.Errorf("invalid item title")
	}
	if strings.ContainsAny(value, "/\\:\t\r\n?#{}") {
		return fmt.Errorf("invalid item title")
	}
	return nil
}

func secretReference(vault, item, field string) (string, error) {
	if strings.TrimSpace(vault) == "" || strings.ContainsAny(vault, "/\\\n\r\t") {
		return "", fmt.Errorf("invalid vault")
	}
	if strings.TrimSpace(item) == "" || strings.ContainsAny(item, "/\\\n\r\t") {
		return "", fmt.Errorf("invalid item")
	}
	if strings.TrimSpace(field) == "" || strings.ContainsAny(field, "/\\\n\r\t") {
		return "", fmt.Errorf("invalid field")
	}
	return "op://" + vault + "/" + item + "/" + field, nil
}

// ValidateItemTemplate accepts {{ip}}, {{hostname}}, and {{serialnumber}}.
func ValidateItemTemplate(template string) error {
	if _, err := renderItem(template, itemName{IP: "192.0.2.1", Hostname: "host", SerialNumber: "serial"}, true); err != nil {
		return fmt.Errorf("credentials.onepassword.item_template is invalid")
	}
	return nil
}

type itemName struct {
	IP           string
	Hostname     string
	SerialNumber string
}

type itemFieldError struct {
	Field   string
	Invalid bool
}

func (e *itemFieldError) Error() string {
	if e == nil {
		return "invalid item template"
	}
	return "invalid item template"
}

func resolveDetached[T any](ctx context.Context, gate chan struct{}, fn func() (T, error)) (T, error) {
	select {
	case gate <- struct{}{}:
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
	type result struct {
		value T
		err   error
	}
	done := make(chan result, 1)
	go func() {
		defer func() { <-gate }()
		value, err := fn()
		done <- result{value, err}
	}()
	select {
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	case got := <-done:
		return got.value, got.err
	}
}

func renderError(err error) error {
	var field *itemFieldError
	if errors.As(err, &field) {
		return &Error{Kind: KindTarget, Field: field.Field, Invalid: field.Invalid}
	}
	return &Error{Kind: KindUnavailable}
}

func renderItem(template string, name itemName, strictIP bool) (string, error) {
	if strings.TrimSpace(template) == "" {
		return "", fmt.Errorf("invalid item template")
	}
	rest := template
	for {
		i := strings.Index(rest, "{{")
		if i < 0 {
			if strings.ContainsAny(rest, "{}") {
				return "", fmt.Errorf("invalid item template")
			}
			break
		}
		if strings.ContainsAny(rest[:i], "{}") {
			return "", fmt.Errorf("invalid item template")
		}
		rest = rest[i:]
		token, ok := itemPlaceholder(rest)
		if !ok {
			return "", fmt.Errorf("invalid item template")
		}
		rest = rest[len(token):]
	}
	values := map[string]string{
		"{{serialnumber}}": name.SerialNumber,
		"{{hostname}}":     name.Hostname,
		"{{ip}}":           name.IP,
	}
	rendered := template
	for _, token := range []string{"{{serialnumber}}", "{{hostname}}", "{{ip}}"} {
		if !strings.Contains(template, token) {
			continue
		}
		value := strings.TrimSpace(values[token])
		if token == "{{ip}}" && strictIP && net.ParseIP(value) == nil {
			return "", fmt.Errorf("invalid item template")
		}
		if value == "" || strings.ContainsAny(value, "/\\ \t\r\n?#{}") {
			field := "ip"
			switch token {
			case "{{hostname}}":
				field = "hostname"
			case "{{serialnumber}}":
				field = "serialnumber"
			}
			return "", &itemFieldError{Field: field, Invalid: value != ""}
		}
		rendered = strings.ReplaceAll(rendered, token, value)
	}
	rendered = strings.TrimSpace(rendered)
	if rendered == "" || strings.ContainsAny(rendered, "/\\ \t\r\n?#{}") {
		return "", fmt.Errorf("invalid item template")
	}
	return rendered, nil
}

func itemPlaceholder(rest string) (string, bool) {
	for _, token := range []string{"{{serialnumber}}", "{{hostname}}", "{{ip}}"} {
		if strings.HasPrefix(rest, token) {
			return token, true
		}
	}
	return "", false
}

// NormalizeIP strips a scheme, brackets, and port and requires an IP address.
func NormalizeIP(target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", &Error{Kind: KindTarget}
	}
	if i := strings.Index(target, "://"); i >= 0 {
		if !validScheme(target[:i]) {
			return "", &Error{Kind: KindTarget}
		}
		target = target[i+3:]
	}
	if cut := strings.IndexAny(target, "/?#"); cut >= 0 {
		target = target[:cut]
	}
	host := target
	switch {
	case strings.HasPrefix(host, "["):
		end := strings.Index(host, "]")
		if end <= 1 {
			return "", &Error{Kind: KindTarget}
		}
		rest := host[end+1:]
		if rest != "" && !strings.HasPrefix(rest, ":") {
			return "", &Error{Kind: KindTarget}
		}
		host = host[1:end]
	default:
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
	}
	host = strings.TrimSuffix(host, ".")
	ip := net.ParseIP(host)
	if ip == nil {
		return "", &Error{Kind: KindTarget}
	}
	return ip.String(), nil
}

func validScheme(scheme string) bool {
	if scheme == "" {
		return false
	}
	for i, r := range scheme {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		case i > 0 && (r >= '0' && r <= '9' || r == '+' || r == '-' || r == '.'):
		default:
			return false
		}
	}
	return true
}
