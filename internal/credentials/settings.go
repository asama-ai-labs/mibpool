// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package credentials

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/prometheus/snmp_exporter/config"
	"go.yaml.in/yaml/v2"
)

const defaultTimeout = 5 * time.Second

// Raw is the credentials block from a targets file.
type Raw struct {
	items yaml.MapSlice
}

// UnmarshalYAML rejects unknown credential keys and a service-account token.
func (r *Raw) UnmarshalYAML(unmarshal func(interface{}) error) error {
	var items yaml.MapSlice
	if err := unmarshal(&items); err != nil {
		return err
	}
	if err := validateRaw(items); err != nil {
		return err
	}
	r.items = items
	return nil
}

// Overrides are CLI values. Empty strings and a non-positive timeout mean omitted.
type Overrides struct {
	Provider string
	Timeout  time.Duration
	Blocks   map[string]map[string]string
}

// Selection is the provider choice after defaults, YAML, and CLI are merged.
type Selection struct {
	Name    string
	Timeout time.Duration
	values  map[string]any
}

// Settings returns the merged settings for a provider.
func (s Selection) Settings(name string) any {
	if s.values == nil {
		return nil
	}
	return s.values[name]
}

// Resolve merges built-in defaults, the targets-file block, then CLI overrides.
func Resolve(raw Raw, cli Overrides, auths map[string]*config.Auth) (Selection, error) {
	return resolve(raw, cli, Deps{Auths: auths})
}

func resolve(raw Raw, cli Overrides, deps Deps) (Selection, error) {
	if cli.Timeout < 0 {
		return Selection{}, fmt.Errorf("credentials.timeout must be greater than zero")
	}
	sel := defaultSelection()
	providerErr := applyRaw(&sel, raw.items)
	if p := strings.ToLower(strings.TrimSpace(cli.Provider)); p != "" {
		name, err := selectableName(p)
		if err != nil {
			return Selection{}, err
		}
		sel.Name = name
		providerErr = nil
	}
	if providerErr != nil {
		return Selection{}, providerErr
	}
	if cli.Timeout > 0 {
		sel.Timeout = cli.Timeout
	}
	for name, values := range cli.Blocks {
		spec, ok := specByName(name)
		if !ok || spec.ApplyOverrides == nil {
			continue
		}
		spec.ApplyOverrides(sel.values[name], values)
	}
	spec, ok := specByName(sel.Name)
	if !ok || !spec.Selectable {
		return Selection{}, fmt.Errorf("credentials.provider must be %s", selectableList())
	}
	if spec.Validate != nil {
		if err := spec.Validate(sel.values[sel.Name], sel.Timeout, deps); err != nil {
			return Selection{}, err
		}
	}
	return sel, nil
}

func defaultSelection() Selection {
	sel := Selection{Timeout: defaultTimeout, values: map[string]any{}}
	for _, spec := range allSpecs() {
		if spec.Defaults != nil {
			sel.values[spec.Name] = spec.Defaults()
		}
		if spec.Default {
			sel.Name = spec.Name
		}
	}
	return sel
}

func applyRaw(sel *Selection, items yaml.MapSlice) error {
	var providerErr error
	for _, item := range items {
		key, _ := item.Key.(string)
		switch key {
		case "provider":
			text, ok := scalarString(item.Value)
			if !ok {
				return fmt.Errorf("credentials.provider is invalid")
			}
			if strings.TrimSpace(text) == "" {
				continue
			}
			name, err := selectableName(text)
			if err != nil {
				providerErr = err
				continue
			}
			sel.Name = name
		case "timeout":
			parsed, err := durationValue(item.Value)
			if err != nil {
				return err
			}
			if parsed <= 0 {
				return fmt.Errorf("credentials.timeout must be greater than zero")
			}
			sel.Timeout = parsed
		default:
			spec, ok := specByName(key)
			if !ok || spec.Merge == nil {
				continue
			}
			if err := spec.Merge(sel.values[key], item.Value); err != nil {
				return err
			}
		}
	}
	return providerErr
}

func selectableName(value string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(value))
	spec, ok := specByName(name)
	if !ok || !spec.Selectable || name == "" {
		return "", fmt.Errorf("credentials.provider must be %s", selectableList())
	}
	return name, nil
}

func selectableList() string {
	var names []string
	for _, spec := range allSpecs() {
		if spec.Selectable {
			names = append(names, spec.Name)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return "unset"
	}
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

func validateRaw(items yaml.MapSlice) error {
	allowed := map[string]struct{}{"provider": {}, "timeout": {}}
	for _, spec := range allSpecs() {
		if spec.Selectable {
			allowed[spec.Name] = struct{}{}
		}
	}
	if err := rejectKeys(items, allowed, "credentials"); err != nil {
		return err
	}
	for _, item := range items {
		key, _ := item.Key.(string)
		if strings.Contains(strings.ToLower(key), "token") {
			return fmt.Errorf("credentials configuration must not include a token; tokens are read only from the environment (OP_SERVICE_ACCOUNT_TOKEN, VAULT_TOKEN)")
		}
		spec, ok := specByName(key)
		if !ok || spec.CheckKeys == nil || item.Value == nil {
			continue
		}
		if err := spec.CheckKeys(item.Value); err != nil {
			return err
		}
	}
	return nil
}

func rejectKeys(raw yaml.MapSlice, allowed map[string]struct{}, where string) error {
	for _, item := range raw {
		key, ok := item.Key.(string)
		if !ok {
			return fmt.Errorf("%s contains an invalid key", where)
		}
		if strings.Contains(strings.ToLower(key), "token") {
			return fmt.Errorf("%s configuration must not include a token; tokens are read only from the environment (OP_SERVICE_ACCOUNT_TOKEN, VAULT_TOKEN)", where)
		}
		if _, ok := allowed[key]; !ok {
			return fmt.Errorf("%s: unknown field %q", where, key)
		}
		if err := rejectNestedTokens(item.Value, where+"."+key); err != nil {
			return err
		}
	}
	return nil
}

func rejectNestedTokens(value any, where string) error {
	nested, ok := value.(yaml.MapSlice)
	if !ok {
		return nil
	}
	for _, item := range nested {
		key, ok := item.Key.(string)
		if !ok {
			continue
		}
		if strings.Contains(strings.ToLower(key), "token") {
			return fmt.Errorf("%s configuration must not include a token; tokens are read only from the environment (OP_SERVICE_ACCOUNT_TOKEN, VAULT_TOKEN)", where)
		}
		if err := rejectNestedTokens(item.Value, where+"."+key); err != nil {
			return err
		}
	}
	return nil
}

func scalarString(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case nil:
		return "", true
	default:
		return "", false
	}
}

func durationValue(value any) (time.Duration, error) {
	switch v := value.(type) {
	case string:
		parsed, err := time.ParseDuration(strings.TrimSpace(v))
		if err != nil || parsed <= 0 {
			return 0, fmt.Errorf("credentials.timeout must be a duration with a unit, such as 5s")
		}
		return parsed, nil
	case time.Duration:
		if v <= 0 {
			return 0, fmt.Errorf("credentials.timeout must be greater than zero")
		}
		return v, nil
	default:
		return 0, fmt.Errorf("credentials.timeout must be a duration with a unit, such as 5s")
	}
}
