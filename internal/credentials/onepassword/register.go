// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package onepassword

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	kingpin "github.com/alecthomas/kingpin/v2"
	"go.yaml.in/yaml/v2"

	sdk "github.com/1password/onepassword-sdk-go"
	"github.com/asama-ai-labs/mibpool/internal/credentials"
)

func init() {
	credentials.Register(credentials.Spec{
		Name:           credentials.NameOnePassword,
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

func defaultSettings() *Settings {
	return &Settings{
		ItemTemplate: "{{ip}}",
		Fields: Fields{
			Username:     "username",
			Password:     "password",
			PrivPassword: "priv_password",
			Community:    "community",
		},
	}
}

type yamlSettings struct {
	Vault        string     `yaml:"vault"`
	ItemTemplate string     `yaml:"item_template"`
	DefaultItem  string     `yaml:"default_item"`
	Fields       yamlFields `yaml:"fields"`
}

type yamlFields struct {
	Username     fieldLabel `yaml:"username"`
	Password     fieldLabel `yaml:"password"`
	PrivPassword fieldLabel `yaml:"priv_password"`
	Community    fieldLabel `yaml:"community"`
}

// fieldLabel is the 1Password label for one of our credentials.
// A string is that label. A mapping puts it under onepassword.
type fieldLabel struct {
	set   bool
	value string
}

func (f *fieldLabel) UnmarshalYAML(unmarshal func(any) error) error {
	var label string
	if err := unmarshal(&label); err == nil {
		f.set = true
		f.value = label
		return nil
	}
	var raw struct {
		OnePassword string `yaml:"onepassword"`
	}
	if err := unmarshal(&raw); err != nil {
		return fmt.Errorf("credentials.onepassword.fields must be a label or a mapping")
	}
	f.set = true
	f.value = raw.OnePassword
	return nil
}

func mergeYAML(settings any, value any) error {
	dst, _ := settings.(*Settings)
	if dst == nil {
		return fmt.Errorf("credentials.onepassword must be a mapping")
	}
	nested, ok := value.(yaml.MapSlice)
	if !ok {
		return fmt.Errorf("credentials.onepassword must be a mapping")
	}
	encoded, err := yaml.Marshal(nested)
	if err != nil {
		return fmt.Errorf("credentials.onepassword must be a mapping")
	}
	var raw yamlSettings
	if err := yaml.Unmarshal(encoded, &raw); err != nil {
		return fmt.Errorf("credentials.onepassword must be a mapping")
	}
	if v := strings.TrimSpace(raw.Vault); v != "" {
		dst.Vault = v
	}
	if v := strings.TrimSpace(raw.ItemTemplate); v != "" {
		dst.ItemTemplate = v
	}
	if v := strings.TrimSpace(raw.DefaultItem); v != "" {
		dst.DefaultItem = v
	}
	dst.Fields.Username = pickLabel(raw.Fields.Username, dst.Fields.Username)
	dst.Fields.Password = pickLabel(raw.Fields.Password, dst.Fields.Password)
	dst.Fields.PrivPassword = pickLabel(raw.Fields.PrivPassword, dst.Fields.PrivPassword)
	dst.Fields.Community = pickLabel(raw.Fields.Community, dst.Fields.Community)
	return nil
}

func pick(value, fallback string) string {
	if v := strings.TrimSpace(value); v != "" {
		return v
	}
	return fallback
}

func pickLabel(field fieldLabel, fallback string) string {
	if !field.set {
		return fallback
	}
	return strings.TrimSpace(field.value)
}

func checkKeys(value any) error {
	nested, ok := value.(yaml.MapSlice)
	if !ok {
		return fmt.Errorf("credentials.onepassword must be a mapping")
	}
	if err := reject(nested, map[string]struct{}{
		"vault": {}, "item_template": {}, "default_item": {}, "fields": {},
	}, "credentials.onepassword"); err != nil {
		return err
	}
	for _, item := range nested {
		name, _ := item.Key.(string)
		if name != "fields" || item.Value == nil {
			continue
		}
		fields, ok := item.Value.(yaml.MapSlice)
		if !ok {
			return fmt.Errorf("credentials.onepassword.fields must be a mapping")
		}
		if err := reject(fields, map[string]struct{}{
			"username": {}, "password": {}, "priv_password": {}, "community": {},
		}, "credentials.onepassword.fields"); err != nil {
			return err
		}
		for _, field := range fields {
			name, _ := field.Key.(string)
			nested, ok := field.Value.(yaml.MapSlice)
			if !ok {
				continue
			}
			if err := reject(nested, map[string]struct{}{
				"onepassword": {},
			}, "credentials.onepassword.fields."+name); err != nil {
				return err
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
			return fmt.Errorf("%s configuration must not include a service account token", where)
		}
		if _, ok := allowed[key]; !ok {
			return fmt.Errorf("%s: unknown field %q", where, key)
		}
	}
	return nil
}

func registerFlags(app *kingpin.Application) func() map[string]string {
	vaultName := app.Flag("credentials.onepassword.vault", "1Password vault name. Overrides the targets file.").String()
	item := app.Flag("credentials.onepassword.item-template", "1Password item name template. Replaces {{ip}}, {{hostname}}, and {{serialnumber}}. Overrides the targets file.").String()
	defaultItem := app.Flag("credentials.onepassword.default-item", "1Password item title used when the device item is missing. Example: \"PDU credentials\".").String()
	user := app.Flag("credentials.onepassword.field.username", "1Password item field label for our username. Overrides the targets file.").String()
	pass := app.Flag("credentials.onepassword.field.password", "1Password item field label for our password. Overrides the targets file.").String()
	priv := app.Flag("credentials.onepassword.field.priv-password", "1Password item field label for our priv_password. Overrides the targets file.").String()
	community := app.Flag("credentials.onepassword.field.community", "1Password item field label for our community. Overrides the targets file.").String()
	return func() map[string]string {
		return map[string]string{
			"vault": *vaultName, "item_template": *item, "default_item": *defaultItem, "username": *user,
			"password": *pass, "priv_password": *priv, "community": *community,
		}
	}
}

func applyOverrides(settings any, values map[string]string) {
	dst, _ := settings.(*Settings)
	if dst == nil {
		return
	}
	if v := strings.TrimSpace(values["vault"]); v != "" {
		dst.Vault = v
	}
	if v := strings.TrimSpace(values["item_template"]); v != "" {
		dst.ItemTemplate = v
	}
	if v := strings.TrimSpace(values["default_item"]); v != "" {
		dst.DefaultItem = v
	}
	dst.Fields.Username = pick(values["username"], dst.Fields.Username)
	dst.Fields.Password = pick(values["password"], dst.Fields.Password)
	dst.Fields.PrivPassword = pick(values["priv_password"], dst.Fields.PrivPassword)
	dst.Fields.Community = pick(values["community"], dst.Fields.Community)
}

func validate(settings any, timeout time.Duration, _ credentials.Deps) error {
	dst, _ := settings.(*Settings)
	if dst == nil {
		return fmt.Errorf("credentials.onepassword.vault is invalid")
	}
	dst.Timeout = timeout
	if err := validName("credentials.onepassword.vault", dst.Vault); err != nil {
		return err
	}
	if err := ValidateItemTemplate(dst.ItemTemplate); err != nil {
		return err
	}
	if dst.DefaultItem != "" {
		if err := validItemTitle(dst.DefaultItem); err != nil {
			return fmt.Errorf("credentials.onepassword.default_item is invalid")
		}
	}
	if err := validName("credentials.onepassword.fields.username", dst.Fields.Username); err != nil {
		return err
	}
	if err := validName("credentials.onepassword.fields.password", dst.Fields.Password); err != nil {
		return err
	}
	if err := validName("credentials.onepassword.fields.priv_password", dst.Fields.PrivPassword); err != nil {
		return err
	}
	if err := validName("credentials.onepassword.fields.community", dst.Fields.Community); err != nil {
		return err
	}
	if timeout <= 0 {
		return fmt.Errorf("credentials.timeout must be greater than zero")
	}
	return nil
}

func validName(field, value string) error {
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, "/\\\n\r\t") {
		return fmt.Errorf("%s is invalid", field)
	}
	return nil
}

// DialFunc opens a 1Password client. Tests set it through credentials.Deps.Hook.
type DialFunc func(context.Context, string) (SecretClient, error)

func startup(settings any, deps credentials.Deps) error {
	if err := requireToken(); err != nil {
		return err
	}
	dst, _ := settings.(*Settings)
	var timeout time.Duration
	if dst != nil {
		timeout = dst.Timeout
	}
	return validate(settings, timeout, deps)
}

func requireToken() error {
	if serviceAccountToken() == "" {
		return fmt.Errorf("OP_SERVICE_ACCOUNT_TOKEN is required when credentials provider is onepassword")
	}
	return nil
}

func open(ctx context.Context, settings any, deps credentials.Deps) (credentials.Provider, error) {
	dst, _ := settings.(*Settings)
	if dst == nil {
		return nil, fmt.Errorf("failed to initialize 1Password client")
	}
	dial, _ := deps.Hook.(DialFunc)
	if dial == nil {
		dial = dialSDK
	}
	client, err := dial(ctx, serviceAccountToken())
	if err != nil {
		return nil, fmt.Errorf("failed to initialize 1Password client")
	}
	provider, err := New(client, *dst)
	if err != nil {
		return nil, err
	}
	provider.defaultProfile = deps.DefaultAuth
	provider.fileSecrets = deps.Secrets
	return provider, nil
}

func serviceAccountToken() string {
	return strings.TrimSpace(os.Getenv("OP_SERVICE_ACCOUNT_TOKEN"))
}

func dialSDK(ctx context.Context, token string) (SecretClient, error) {
	client, err := sdk.NewClient(ctx, sdk.WithServiceAccountToken(token), sdk.WithIntegrationInfo("mibpool", "1.0.0"))
	if err != nil {
		return nil, err
	}
	return client.Secrets(), nil
}
