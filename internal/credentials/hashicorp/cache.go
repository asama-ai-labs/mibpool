// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package hashicorp

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"sync"
	"time"
)

const (
	// foundTTL is how long a secret read from Vault is reused.
	foundTTL = 5 * time.Minute
	// missingTTL is how long "no such secret" is remembered. It keeps a fleet
	// with no per-device secret from asking Vault twice on every scrape.
	missingTTL = 30 * time.Second
	// lookupAttempts bounds the retries for one Vault read, all inside the
	// credentials.timeout budget.
	lookupAttempts = 3
	// maxMissingEntries bounds the remembered misses. With a template that uses
	// {{hostname}} or {{serialnumber}} the caller chooses the path, so without a
	// bound a stream of distinct names would grow the map without end. A miss
	// that does not fit is simply not remembered; it costs one more Vault read.
	maxMissingEntries = 4096
)

// retryBackoff is the base delay between attempts. Tests shorten it.
var retryBackoff = 100 * time.Millisecond

// secretData holds the four credentials read from one Vault secret. Only the
// keys mapped by Fields are kept. invalid records, per credential, why a key
// that was present cannot be used; it never holds a value.
type secretData struct {
	values  map[string]string
	invalid map[string]string
}

func (d secretData) clone() secretData {
	out := secretData{values: make(map[string]string, len(d.values))}
	for k, v := range d.values {
		out.values[k] = v
	}
	if len(d.invalid) > 0 {
		out.invalid = make(map[string]string, len(d.invalid))
		for k, v := range d.invalid {
			out.invalid[k] = v
		}
	}
	return out
}

type foundEntry struct {
	data    secretData
	expires time.Time
}

type secretCall struct {
	done chan struct{}
	data secretData
	err  error
}

// secretCache remembers secrets and misses, and merges concurrent reads of the
// same path into one Vault request.
type secretCache struct {
	mu       sync.Mutex
	now      func() time.Time
	found    map[string]foundEntry
	missing  map[string]time.Time
	inflight map[string]*secretCall
	// lastSweep is when expired misses were last removed.
	lastSweep time.Time
}

func newSecretCache() *secretCache {
	return &secretCache{
		now:      time.Now,
		found:    map[string]foundEntry{},
		missing:  map[string]time.Time{},
		inflight: map[string]*secretCall{},
	}
}

// fresh returns a secret that is still within foundTTL, or reports a recent miss.
func (c *secretCache) fresh(key string) (data secretData, found, missing bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ent, ok := c.found[key]; ok && c.now().Before(ent.expires) {
		return ent.data.clone(), true, false
	}
	if until, ok := c.missing[key]; ok {
		if c.now().Before(until) {
			return secretData{}, false, true
		}
		delete(c.missing, key)
	}
	return secretData{}, false, false
}

// stale returns the last good secret whatever its age. It is used only when
// Vault is unavailable.
func (c *secretCache) stale(key string) (secretData, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ent, ok := c.found[key]
	if !ok {
		return secretData{}, false
	}
	return ent.data.clone(), true
}

func (c *secretCache) remember(key string, data secretData) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.found[key] = foundEntry{data: data.clone(), expires: c.now().Add(foundTTL)}
	delete(c.missing, key)
}

// markMissing records a miss and drops any old copy: a removed secret must not
// be served from an old entry. Expired misses are removed here, at most once per
// missingTTL, and when the map is full. Only misses are reclaimed: a found
// secret is kept because it is what lets an outage be survived.
func (c *secretCache) markMissing(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.found, key)
	now := c.now()
	if now.Sub(c.lastSweep) >= missingTTL || len(c.missing) >= maxMissingEntries {
		for k, until := range c.missing {
			if !now.Before(until) {
				delete(c.missing, k)
			}
		}
		c.lastSweep = now
	}
	if len(c.missing) >= maxMissingEntries {
		return
	}
	c.missing[key] = now.Add(missingTTL)
}

// forget drops the old copy after Vault refused the request. A token or policy
// problem must be seen, not hidden behind a stale secret.
func (c *secretCache) forget(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.found, key)
}

// flight runs fn once for concurrent callers with the same key. The read runs
// on its own goroutine, so no caller owns it: each caller waits on its own
// context and may leave without cancelling the read for the others.
func (c *secretCache) flight(ctx context.Context, key string, fn func() (secretData, error)) (secretData, error) {
	c.mu.Lock()
	call := c.inflight[key]
	if call == nil {
		call = &secretCall{done: make(chan struct{})}
		c.inflight[key] = call
		go func() {
			call.data, call.err = fn()
			close(call.done)
			c.mu.Lock()
			delete(c.inflight, key)
			c.mu.Unlock()
		}()
	}
	c.mu.Unlock()

	select {
	case <-ctx.Done():
		return secretData{}, &Error{Kind: KindUnavailable}
	case <-call.done:
		return call.data.clone(), call.err
	}
}

// secret returns the credentials stored at path. Order: a fresh cached copy, a
// merged Vault read, and, only when Vault is unavailable, the last good copy.
func (p *Provider) secret(ctx context.Context, path string) (secretData, error) {
	key := p.settings.Mount + "\x00" + path
	if data, found, missing := p.cache.fresh(key); found {
		return data, nil
	} else if missing {
		return secretData{}, &Error{Kind: KindNotFound, Mount: p.settings.Mount, Path: path}
	}
	// The read is shared by every caller that needs this path, so it must not
	// die with the first caller's request. It keeps its own credentials.timeout.
	shared := context.WithoutCancel(ctx)
	data, err := p.cache.flight(ctx, key, func() (secretData, error) {
		return p.resolve(shared, key, path)
	})
	if err == nil {
		return data, nil
	}
	var vaultErr *Error
	if errors.As(err, &vaultErr) && vaultErr.Kind == KindUnavailable {
		if old, ok := p.cache.stale(key); ok {
			p.noteStale(path)
			return old, nil
		}
	}
	return secretData{}, err
}

func (p *Provider) resolve(ctx context.Context, key, path string) (secretData, error) {
	budget, cancel := context.WithTimeout(ctx, p.settings.Timeout)
	defer cancel()
	var last *Error
retry:
	for attempt := 0; attempt < lookupAttempts; attempt++ {
		if budget.Err() != nil {
			break
		}
		raw, err := p.reader.Read(budget, path)
		if err == nil {
			if len(raw) == 0 {
				// A soft-deleted KV v2 secret reads as empty data with no error.
				p.cache.markMissing(key)
				return secretData{}, &Error{Kind: KindNotFound, Mount: p.settings.Mount, Path: path}
			}
			data := parseSecret(raw, p.settings.Fields)
			p.cache.remember(key, data)
			return data, nil
		}
		vaultErr := asError(err)
		vaultErr.Mount, vaultErr.Path = p.settings.Mount, path
		switch vaultErr.Kind {
		case KindNotFound:
			p.cache.markMissing(key)
			return secretData{}, vaultErr
		case KindDenied:
			p.cache.forget(key)
			return secretData{}, vaultErr
		case KindMount:
			return secretData{}, vaultErr
		}
		last = vaultErr
		if attempt+1 == lookupAttempts {
			break
		}
		timer := time.NewTimer(time.Duration(attempt+1) * retryBackoff)
		select {
		case <-budget.Done():
			timer.Stop()
			break retry
		case <-timer.C:
		}
	}
	if last == nil {
		last = &Error{Kind: KindUnavailable, Mount: p.settings.Mount, Path: path}
	}
	return secretData{}, last
}

// asError turns any reader error into an *Error. An unknown error is treated
// as Vault being unavailable, never as a missing secret.
func asError(err error) *Error {
	var vaultErr *Error
	if errors.As(err, &vaultErr) {
		cp := *vaultErr
		return &cp
	}
	return &Error{Kind: KindUnavailable}
}

// maxSafeInteger is the largest integer a JSON number carries exactly.
const maxSafeInteger = 1 << 53

// parseSecret picks the four mapped keys out of a secret's data. A text value
// is used as is. A number is accepted only when it is a whole number Vault can
// have kept exactly; Vault itself rewrites 1.10 as 1.1 and large integers lose
// digits, so anything else must be stored as text. Booleans, lists, objects and
// null are not credentials.
func parseSecret(raw map[string]any, fields Fields) secretData {
	data := secretData{values: map[string]string{}}
	for _, logical := range []string{fieldCommunity, fieldUsername, fieldPassword, fieldPrivPassword} {
		key, _ := fields.name(logical)
		value, present := raw[key]
		if !present {
			continue
		}
		text, reason := coerce(value)
		switch {
		case reason != "":
			if data.invalid == nil {
				data.invalid = map[string]string{}
			}
			data.invalid[logical] = reason
		case text != "":
			data.values[logical] = text
		}
	}
	return data
}

func coerce(value any) (text, reason string) {
	const store = "; store it as a string"
	switch v := value.(type) {
	case string:
		return v, ""
	case json.Number:
		n, err := strconv.ParseInt(v.String(), 10, 64)
		if err != nil || n > maxSafeInteger || n < -maxSafeInteger {
			return "", "number is not a whole number within 2^53" + store
		}
		return strconv.FormatInt(n, 10), ""
	case int:
		return strconv.FormatInt(int64(v), 10), ""
	case int64:
		return strconv.FormatInt(v, 10), ""
	case float64:
		if v != math.Trunc(v) || math.Abs(v) > maxSafeInteger {
			return "", "number is not a whole number within 2^53" + store
		}
		return strconv.FormatInt(int64(v), 10), ""
	case bool:
		return "", "value is a boolean" + store
	case nil:
		return "", "value is null"
	default:
		return "", "value is a list or object" + store
	}
}
