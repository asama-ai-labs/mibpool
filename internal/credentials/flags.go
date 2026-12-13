// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package credentials

import (
	"strings"
	"time"

	kingpin "github.com/alecthomas/kingpin/v2"
)

// Flags holds core CLI overrides and each provider's flag reader.
type Flags struct {
	provider *string
	timeout  *time.Duration
	blocks   []flagBlock
}

type flagBlock struct {
	name string
	read func() map[string]string
}

// AddFlags registers credentials.provider, credentials.timeout, and each
// provider's own flags. The service-account token is not a flag.
func AddFlags(app *kingpin.Application) *Flags {
	flags := &Flags{}
	flags.provider = app.Flag("credentials.provider", "Credential provider ("+selectableList()+"). Overrides the targets file. Tokens are read only from the environment (OP_SERVICE_ACCOUNT_TOKEN, VAULT_TOKEN).").String()
	flags.timeout = app.Flag("credentials.timeout", "Timeout for a remote credential lookup (1Password or Vault). Overrides the targets file.").Duration()
	for _, spec := range allSpecs() {
		if spec.RegisterFlags == nil {
			continue
		}
		flags.blocks = append(flags.blocks, flagBlock{name: spec.Name, read: spec.RegisterFlags(app)})
	}
	return flags
}

// Overrides reads the parsed CLI values.
func (f *Flags) Overrides() Overrides {
	if f == nil {
		return Overrides{}
	}
	out := Overrides{Blocks: map[string]map[string]string{}}
	if f.provider != nil {
		out.Provider = strings.TrimSpace(*f.provider)
	}
	if f.timeout != nil {
		out.Timeout = *f.timeout
	}
	for _, block := range f.blocks {
		if block.read == nil {
			continue
		}
		out.Blocks[block.name] = block.read()
	}
	return out
}
