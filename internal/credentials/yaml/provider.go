// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

// Package yaml is the default credential provider. SNMP secrets stay in the
// targets file, and a scrape uses the shared auth profile.
package yaml

import (
	"context"
	"fmt"
	"time"

	"github.com/prometheus/snmp_exporter/config"

	"github.com/asama-ai-labs/mibpool/internal/credentials"
)

func init() {
	credentials.Register(credentials.Spec{
		Name:       credentials.NameYAML,
		Selectable: true,
		Default:    true,
		Validate: func(_ any, _ time.Duration, deps credentials.Deps) error {
			return validateAuthSecrets(deps.Auths)
		},
		Open: func(context.Context, any, credentials.Deps) (credentials.Provider, error) {
			return provider{}, nil
		},
	})
}

type provider struct{}

func (provider) Apply(_ context.Context, _ credentials.Subject, base *config.Auth) (*config.Auth, error) {
	return base, nil
}

func validateAuthSecrets(auths map[string]*config.Auth) error {
	for name, auth := range auths {
		if auth == nil || auth.Version != 3 {
			continue
		}
		switch auth.SecurityLevel {
		case "authPriv":
			if auth.PrivPassword == "" {
				return fmt.Errorf("auths[%s]: priv password is missing, required for SNMPv3 with priv", name)
			}
			fallthrough
		case "authNoPriv":
			if auth.Password == "" {
				return fmt.Errorf("auths[%s]: auth password is missing, required for SNMPv3 with auth", name)
			}
			fallthrough
		case "noAuthNoPriv":
			if auth.Username == "" {
				return fmt.Errorf("auths[%s]: auth username is missing, required for SNMPv3", name)
			}
		}
	}
	return nil
}
