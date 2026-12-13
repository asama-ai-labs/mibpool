// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package onepassword

import (
	"context"
	"errors"
	"strings"
	"time"

	sdk "github.com/1password/onepassword-sdk-go"
)

// secrets returns the fields for refs. A success is reused for secretCacheTTL.
// A failed refresh is retried, then the last success is reused when 1Password
// is unavailable. A missing item is not cached and is not served from an old entry.
func (p *Provider) secrets(ctx context.Context, logicalToRef map[string]string, refs []string) (map[string]string, error) {
	key := strings.Join(refs, "\n")
	if values, ok := p.cached(key, true); ok {
		return values, nil
	}
	values, err := p.singleflight(ctx, key, func() (map[string]string, error) {
		return p.resolveSecrets(ctx, key, logicalToRef, refs)
	})
	if err == nil {
		return values, nil
	}
	if unavailable(err) {
		if values, ok := p.cached(key, false); ok {
			return values, nil
		}
	}
	return nil, err
}

func (p *Provider) resolveSecrets(ctx context.Context, key string, logicalToRef map[string]string, refs []string) (map[string]string, error) {
	budget, cancel := context.WithTimeout(ctx, p.settings.Timeout)
	defer cancel()
	var last error
retry:
	for attempt := 0; attempt < lookupAttempts; attempt++ {
		if budget.Err() != nil {
			break
		}
		values, err := p.resolveOnce(budget, logicalToRef, refs)
		if err == nil {
			p.remember(key, values)
			return values, nil
		}
		last = err
		if !unavailable(err) || budget.Err() != nil {
			return nil, err
		}
		if attempt+1 == lookupAttempts {
			break
		}
		timer := time.NewTimer(time.Duration(attempt+1) * 100 * time.Millisecond)
		select {
		case <-budget.Done():
			timer.Stop()
			break retry
		case <-timer.C:
		}
	}
	if last == nil {
		last = &Error{Kind: KindUnavailable}
	}
	return nil, last
}

func (p *Provider) resolveOnce(ctx context.Context, logicalToRef map[string]string, refs []string) (map[string]string, error) {
	// The 1Password SDK runs a shared WASM module. Cancelling the context passed
	// into that module closes it for every later lookup. Wait on our timeout,
	// and call the SDK with a context that is not cancelled.
	resolved, err := resolveDetached(ctx, p.sdkGate, func() (sdk.ResolveAllResponse, error) {
		return p.client.ResolveAll(context.Background(), refs)
	})
	if err != nil {
		return nil, &Error{Kind: KindUnavailable}
	}
	values := make(map[string]string, len(logicalToRef))
	for logical, ref := range logicalToRef {
		resp, ok := resolved.IndividualResponses[ref]
		if !ok || resp.Error != nil || resp.Content == nil || resp.Content.Secret == "" {
			if resp.Error != nil && !isNotFound(resp.Error.Type) {
				return nil, &Error{Kind: KindUnavailable}
			}
			return nil, &Error{Kind: KindNotFound}
		}
		values[logical] = resp.Content.Secret
	}
	return values, nil
}

func (p *Provider) singleflight(ctx context.Context, key string, fn func() (map[string]string, error)) (map[string]string, error) {
	p.mu.Lock()
	if call := p.inflight[key]; call != nil {
		p.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, &Error{Kind: KindUnavailable}
		case <-call.done:
			return cloneValues(call.vals), call.err
		}
	}
	call := &secretCall{done: make(chan struct{})}
	p.inflight[key] = call
	p.mu.Unlock()

	vals, err := fn()
	call.vals, call.err = vals, err
	close(call.done)

	p.mu.Lock()
	delete(p.inflight, key)
	p.mu.Unlock()
	return vals, err
}

func (p *Provider) cached(key string, fresh bool) (map[string]string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ent, ok := p.cache[key]
	if !ok || (fresh && time.Now().After(ent.expires)) {
		return nil, false
	}
	return cloneValues(ent.values), true
}

func (p *Provider) remember(key string, values map[string]string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cache[key] = cachedSecrets{values: cloneValues(values), expires: time.Now().Add(secretCacheTTL)}
}

func cloneValues(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func unavailable(err error) bool {
	var opErr *Error
	return errors.As(err, &opErr) && opErr.Kind == KindUnavailable
}
