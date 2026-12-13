// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package hashicorp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	kingpin "github.com/alecthomas/kingpin/v2"
	"go.yaml.in/yaml/v2"

	"github.com/asama-ai-labs/mibpool/internal/credentials"
)

// expirySoon is the token time left below which startup logs a warning.
const expirySoon = 7 * 24 * time.Hour

func init() {
	credentials.Register(credentials.Spec{
		Name:           credentials.NameHashicorp,
		Selectable:     true,
		Defaults:       func() any { return defaultSettings() },
		Merge:          mergeYAML,
		CheckKeys:      checkKeys,
		RegisterFlags:  registerFlags,
		ApplyOverrides: applyOverrides,
		Validate:       validate,
		Startup:        startup,
		Open:           open,
	})
}

func env(name string) string { return strings.TrimSpace(os.Getenv(name)) }

// vaultToken is read only from the environment. It is not a flag and not a
// targets-file key.
func vaultToken() string { return env("VAULT_TOKEN") }

// defaultSettings are the built-in defaults with the standard Vault environment
// variables applied. YAML and flags are layered on top of these.
func defaultSettings() *Settings {
	settings := &Settings{
		Address:      env("VAULT_ADDR"),
		Mount:        env("VAULT_MOUNT_PATH"),
		KVVersion:    "2",
		PathTemplate: "{{ip}}",
		Namespace:    env("VAULT_NAMESPACE"),
		CACert:       env("VAULT_CACERT"),
		Fields: Fields{
			Username:     fieldUsername,
			Password:     fieldPassword,
			PrivPassword: fieldPrivPassword,
			Community:    fieldCommunity,
		},
	}
	if raw := env("VAULT_SKIP_VERIFY"); raw != "" {
		skip, err := strconv.ParseBool(raw)
		if err != nil {
			settings.envErr = "VAULT_SKIP_VERIFY must be true or false"
		} else {
			settings.InsecureSkipVerify = skip
		}
	}
	return settings
}

type yamlSettings struct {
	Address      *string    `yaml:"address"`
	Mount        *string    `yaml:"mount"`
	KVVersion    *string    `yaml:"kv_version"`
	PathTemplate *string    `yaml:"path_template"`
	DefaultPath  *string    `yaml:"default_path"`
	Namespace    *string    `yaml:"namespace"`
	Fields       yamlFields `yaml:"fields"`
}

type yamlFields struct {
	Username     *string `yaml:"username"`
	Password     *string `yaml:"password"`
	PrivPassword *string `yaml:"priv_password"`
	Community    *string `yaml:"community"`
}

func mergeYAML(settings any, value any) error {
	dst, _ := settings.(*Settings)
	if dst == nil {
		return errors.New("credentials.hashicorp must be a mapping")
	}
	nested, ok := value.(yaml.MapSlice)
	if !ok {
		return errors.New("credentials.hashicorp must be a mapping")
	}
	encoded, err := yaml.Marshal(nested)
	if err != nil {
		return errors.New("credentials.hashicorp must be a mapping")
	}
	var raw yamlSettings
	if err := yaml.Unmarshal(encoded, &raw); err != nil {
		return errors.New("credentials.hashicorp must be a mapping with text values")
	}
	set := func(into *string, from *string) {
		if from != nil {
			if v := strings.TrimSpace(*from); v != "" {
				*into = v
			}
		}
	}
	set(&dst.Address, raw.Address)
	set(&dst.Mount, raw.Mount)
	set(&dst.KVVersion, raw.KVVersion)
	set(&dst.PathTemplate, raw.PathTemplate)
	set(&dst.DefaultPath, raw.DefaultPath)
	set(&dst.Namespace, raw.Namespace)
	// A key that is present but empty is kept empty so that validation names it.
	field := func(into *string, from *string) {
		if from != nil {
			*into = strings.TrimSpace(*from)
		}
	}
	field(&dst.Fields.Username, raw.Fields.Username)
	field(&dst.Fields.Password, raw.Fields.Password)
	field(&dst.Fields.PrivPassword, raw.Fields.PrivPassword)
	field(&dst.Fields.Community, raw.Fields.Community)
	return nil
}

// envOnlyKeys are accepted from the environment or a flag, never the targets
// file: a file kept in git must not be able to turn off certificate checks.
var envOnlyKeys = map[string]string{
	"ca_cert":              "VAULT_CACERT or --credentials.hashicorp.ca-cert",
	"insecure_skip_verify": "VAULT_SKIP_VERIFY or --credentials.hashicorp.insecure-skip-verify",
}

func checkKeys(value any) error {
	nested, ok := value.(yaml.MapSlice)
	if !ok {
		return errors.New("credentials.hashicorp must be a mapping")
	}
	if err := reject(nested, map[string]struct{}{
		"address": {}, "mount": {}, "kv_version": {}, "path_template": {},
		"default_path": {}, "namespace": {}, "fields": {},
	}, "credentials.hashicorp"); err != nil {
		return err
	}
	for _, item := range nested {
		name, _ := item.Key.(string)
		if name != "fields" || item.Value == nil {
			continue
		}
		fields, ok := item.Value.(yaml.MapSlice)
		if !ok {
			return errors.New("credentials.hashicorp.fields must be a mapping")
		}
		if err := reject(fields, map[string]struct{}{
			"username": {}, "password": {}, "priv_password": {}, "community": {},
		}, "credentials.hashicorp.fields"); err != nil {
			return err
		}
		for _, field := range fields {
			if _, isMap := field.Value.(yaml.MapSlice); isMap {
				key, _ := field.Key.(string)
				return fmt.Errorf("credentials.hashicorp.fields.%s must be the key name in the Vault secret", key)
			}
		}
	}
	return nil
}

func reject(raw yaml.MapSlice, allowed map[string]struct{}, where string) error {
	for _, item := range raw {
		key, ok := item.Key.(string)
		if !ok {
			return fmt.Errorf("%s contains an invalid key", where)
		}
		if strings.Contains(strings.ToLower(key), "token") {
			return fmt.Errorf("%s configuration must not include a token; set VAULT_TOKEN in the environment", where)
		}
		if source, ok := envOnlyKeys[key]; ok {
			return fmt.Errorf("%s.%s is not accepted in the targets file; use %s", where, key, source)
		}
		if _, ok := allowed[key]; !ok {
			return fmt.Errorf("%s: unknown field %q", where, key)
		}
	}
	return nil
}

func registerFlags(app *kingpin.Application) func() map[string]string {
	address := app.Flag("credentials.hashicorp.address", "Vault address, for example https://vault.example.com:8200. Overrides VAULT_ADDR and the targets file.").String()
	mount := app.Flag("credentials.hashicorp.mount", "Vault KV mount, for example snmp or tenants/abc. Overrides VAULT_MOUNT_PATH and the targets file.").String()
	kv := app.Flag("credentials.hashicorp.kv-version", "KV engine version of the mount: 2 (default), 1, or auto to ask Vault.").String()
	template := app.Flag("credentials.hashicorp.path-template", "Secret path template. Replaces {{ip}}, {{hostname}} and {{serialnumber}}; may contain / for a subfolder, for example abc@gmail.com/{{ip}}.").String()
	defaultPath := app.Flag("credentials.hashicorp.default-path", "Secret path used when a device has no secret of its own. Default: the template with \"default\" in place of every placeholder.").String()
	namespace := app.Flag("credentials.hashicorp.namespace", "Vault Enterprise namespace. Overrides VAULT_NAMESPACE and the targets file.").String()
	caCert := app.Flag("credentials.hashicorp.ca-cert", "PEM file with the CA that signed the Vault certificate. Overrides VAULT_CACERT.").String()
	skipVerifyFlag := app.Flag("credentials.hashicorp.insecure-skip-verify", "Do not verify the Vault certificate. For testing only. Same as VAULT_SKIP_VERIFY=true. Use --no-credentials.hashicorp.insecure-skip-verify to verify even when VAULT_SKIP_VERIFY=true.")
	skipVerify := skipVerifyFlag.Bool()
	var skipVerifySet bool
	skipVerifyFlag.IsSetByUser(&skipVerifySet)
	user := app.Flag("credentials.hashicorp.field.username", "Key in the Vault secret that holds the SNMP username.").String()
	pass := app.Flag("credentials.hashicorp.field.password", "Key in the Vault secret that holds the SNMP auth password.").String()
	priv := app.Flag("credentials.hashicorp.field.priv-password", "Key in the Vault secret that holds the SNMP privacy password.").String()
	community := app.Flag("credentials.hashicorp.field.community", "Key in the Vault secret that holds the SNMP community.").String()
	return func() map[string]string {
		values := map[string]string{
			"address": *address, "mount": *mount, "kv_version": *kv,
			"path_template": *template, "default_path": *defaultPath, "namespace": *namespace,
			"ca_cert": *caCert, "username": *user, "password": *pass,
			"priv_password": *priv, "community": *community,
		}
		// Only a flag that was actually given counts, whichever way it was set:
		// "--no-…" must be able to override VAULT_SKIP_VERIFY=true.
		if skipVerifySet {
			values["insecure_skip_verify"] = strconv.FormatBool(*skipVerify)
		}
		return values
	}
}

func applyOverrides(settings any, values map[string]string) {
	dst, _ := settings.(*Settings)
	if dst == nil {
		return
	}
	pick := func(into *string, key string) {
		if v := strings.TrimSpace(values[key]); v != "" {
			*into = v
		}
	}
	pick(&dst.Address, "address")
	pick(&dst.Mount, "mount")
	pick(&dst.KVVersion, "kv_version")
	pick(&dst.PathTemplate, "path_template")
	pick(&dst.DefaultPath, "default_path")
	pick(&dst.Namespace, "namespace")
	pick(&dst.CACert, "ca_cert")
	pick(&dst.Fields.Username, "username")
	pick(&dst.Fields.Password, "password")
	pick(&dst.Fields.PrivPassword, "priv_password")
	pick(&dst.Fields.Community, "community")
	switch values["insecure_skip_verify"] {
	case "true":
		dst.InsecureSkipVerify = true
	case "false":
		dst.InsecureSkipVerify = false
	}
}

func validate(settings any, timeout time.Duration, _ credentials.Deps) error {
	dst, _ := settings.(*Settings)
	if dst == nil {
		return errors.New("credentials.hashicorp is invalid")
	}
	if dst.envErr != "" {
		return errors.New(dst.envErr)
	}
	dst.Timeout = timeout
	if timeout <= 0 {
		return errors.New("credentials.timeout must be greater than zero")
	}
	if err := validAddress(dst.Address); err != nil {
		return err
	}
	mount, err := normalizeMount(dst.Mount)
	if err != nil {
		return err
	}
	dst.Mount = mount
	if dst.KVVersion, err = normalizeKVVersion(dst.KVVersion); err != nil {
		return err
	}
	if err := ValidatePathTemplate(dst.PathTemplate); err != nil {
		return err
	}
	if dst.DefaultPath != "" {
		if err := ValidateDefaultPath(dst.DefaultPath); err != nil {
			return err
		}
	}
	for logical, key := range map[string]string{
		fieldUsername: dst.Fields.Username, fieldPassword: dst.Fields.Password,
		fieldPrivPassword: dst.Fields.PrivPassword, fieldCommunity: dst.Fields.Community,
	} {
		if err := validKey(key); err != nil {
			return fmt.Errorf("credentials.hashicorp.fields.%s is invalid", logical)
		}
	}
	return nil
}

func validAddress(address string) error {
	const hint = "credentials.hashicorp.address must be an http or https URL (set it, VAULT_ADDR, or --credentials.hashicorp.address)"
	if strings.TrimSpace(address) == "" {
		return errors.New(hint)
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return errors.New(hint)
	}
	if parsed.User != nil {
		return errors.New("credentials.hashicorp.address must not contain a user or password")
	}
	return nil
}

func validKey(key string) error {
	if strings.TrimSpace(key) == "" {
		return errors.New("empty")
	}
	for _, r := range key {
		if unicode.IsControl(r) {
			return errors.New("control character")
		}
	}
	return nil
}

func startup(settings any, deps credentials.Deps) error {
	if vaultToken() == "" {
		return errors.New("VAULT_TOKEN is required when credentials provider is hashicorp")
	}
	dst, _ := settings.(*Settings)
	if dst == nil {
		return errors.New("credentials.hashicorp is invalid")
	}
	if dst.CACert != "" {
		if _, err := os.Stat(dst.CACert); err != nil {
			return errors.New("the Vault CA certificate file cannot be read")
		}
	}
	return validate(settings, dst.Timeout, deps)
}

func open(ctx context.Context, settings any, deps credentials.Deps) (credentials.Provider, error) {
	dst, _ := settings.(*Settings)
	if dst == nil {
		return nil, errors.New("failed to initialize HashiCorp Vault client")
	}
	dial, _ := deps.Hook.(DialFunc)
	if dial == nil {
		dial = dialSDK
	}
	reader, err := dial(ctx, *dst, vaultToken())
	if err != nil {
		// The dialer's error text is not passed on: it must not carry the token.
		return nil, errors.New("failed to initialize HashiCorp Vault client")
	}
	provider, err := New(reader, *dst)
	if err != nil {
		_ = reader.Close()
		return nil, err
	}
	provider.defaultProfile = deps.DefaultAuth
	provider.fileSecrets = deps.Secrets
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	provider.logger = logger
	if err := provider.startupChecks(ctx, logger); err != nil {
		_ = provider.Close()
		return nil, err
	}
	return provider, nil
}

// startupChecks warns about risky settings, then asks Vault about the token and
// the mount. A token Vault rejects, or a mount that does not match the
// configuration, fails startup: every scrape would fail anyway. A Vault that
// cannot be reached only logs a warning, so a Vault outage during a restart
// does not stop mibpool from serving; the first scrapes that need it report 503.
func (p *Provider) startupChecks(ctx context.Context, logger *slog.Logger) error {
	if p.settings.InsecureSkipVerify {
		logger.Warn("HashiCorp Vault TLS certificate verification is disabled; use this for testing only")
	}
	if strings.HasPrefix(strings.ToLower(p.settings.Address), "http://") {
		logger.Warn("HashiCorp Vault address uses plain HTTP; the token and secrets are not encrypted in transit")
	}
	budget, cancel := context.WithTimeout(ctx, p.settings.Timeout)
	defer cancel()

	info, err := p.reader.Token(budget)
	if err != nil {
		vaultErr := asError(err)
		switch {
		case vaultErr.Kind == KindDenied && vaultErr.TokenInvalid:
			return fmt.Errorf("HashiCorp Vault rejected VAULT_TOKEN: %s", vaultErr.Hint)
		case vaultErr.Kind == KindDenied:
			// The token is accepted but its policy has no access to
			// auth/token/lookup-self (a token created without the default
			// policy). Reading secrets does not need it, so carry on: only the
			// expiry warning is lost.
			logger.Warn("HashiCorp Vault token cannot look itself up (no access to auth/token/lookup-self); its expiry will not be checked")
		default:
			logger.Warn("HashiCorp Vault is not reachable at startup; scrapes will retry", "mount", p.settings.Mount)
			return nil
		}
	} else {
		logger.Info("HashiCorp Vault token checked", "expires_in", describe(info.TTL), "renewable", info.Renewable)
		if info.TTL > 0 && info.TTL < expirySoon {
			logger.Warn("HashiCorp Vault token expires soon; create a periodic token or replace it", "expires_in", describe(info.TTL))
		}
		for _, policy := range info.Policies {
			if policy == "root" {
				logger.Warn("mibpool is using a root token; use a token with a read-only policy on the mount")
				break
			}
		}
	}

	version, err := p.reader.MountVersion(budget)
	if err != nil {
		vaultErr := asError(err)
		switch {
		case vaultErr.Kind == KindMount:
			// Vault answered, and the mount is not a usable KV engine: every
			// lookup would fail, so refuse to start.
			return fmt.Errorf("mount %q cannot be used: %s", p.settings.Mount, vaultErr.Reason)
		case vaultErr.Kind == KindDenied && p.settings.KVVersion == "auto":
			return fmt.Errorf("cannot determine the KV version of mount %q: %s", p.settings.Mount, vaultErr.Hint)
		case vaultErr.Kind == KindDenied:
			logger.Warn("could not verify the KV version of the mount", "mount", p.settings.Mount, "hint", vaultErr.Hint)
		}
		return nil
	}
	if p.settings.KVVersion != "auto" && p.settings.KVVersion != strconv.Itoa(version) {
		return fmt.Errorf("credentials.hashicorp.kv_version is %s but mount %q is KV version %d", p.settings.KVVersion, p.settings.Mount, version)
	}
	return nil
}
