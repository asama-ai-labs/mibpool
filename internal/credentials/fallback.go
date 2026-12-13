// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package credentials

import (
	"context"
	"errors"

	"github.com/prometheus/snmp_exporter/config"
)

// DefaultName is the item title used when a target has no secret of its own.
// With item template {{ip}} the item is "default"; with pdu-{{ip}} it is "pdu-default".
const DefaultName = "default"

// ErrNotFound means this step has no secret. The lookup chain tries the next step.
var ErrNotFound = errors.New("credentials not found")

// FirstAuth returns the first auth a step accepts.
// A step returns ErrNotFound to continue. Any other error stops the chain.
func FirstAuth(ctx context.Context, steps ...func(context.Context) (*config.Auth, error)) (*config.Auth, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	var missed error
	for _, step := range steps {
		if step == nil {
			continue
		}
		auth, err := step(ctx)
		if err == nil && auth != nil {
			return auth, nil
		}
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		if err != nil {
			missed = err
			continue
		}
		missed = ErrNotFound
	}
	if missed == nil {
		missed = ErrNotFound
	}
	return nil, missed
}
