// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package hashicorp

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func newTestCache() (*secretCache, *clock) {
	c := newSecretCache()
	clk := &clock{now: time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)}
	c.now = func() time.Time {
		clk.mu.Lock()
		defer clk.mu.Unlock()
		return clk.now
	}
	return c, clk
}

func (c *secretCache) sizes() (found, missing int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.found), len(c.missing)
}

// Expired misses must not pile up: with a template that uses {{hostname}} the
// caller chooses the path, so every distinct name is a new key.
func TestExpiredMissesAreReclaimed(t *testing.T) {
	c, clk := newTestCache()
	for i := 0; i < 200; i++ {
		c.markMissing(fmt.Sprintf("snmp\x00host-%d", i))
	}
	if _, missing := c.sizes(); missing != 200 {
		t.Fatalf("misses = %d, want 200", missing)
	}
	clk.advance(missingTTL + time.Second)
	c.markMissing("snmp\x00one-more")
	if _, missing := c.sizes(); missing != 1 {
		t.Fatalf("misses after the TTL = %d, want 1 (the expired ones are removed)", missing)
	}
}

func TestAnExpiredMissIsRemovedWhenItIsLookedUp(t *testing.T) {
	c, clk := newTestCache()
	c.markMissing("snmp\x00a")
	clk.advance(missingTTL + time.Second)
	if _, _, missing := c.fresh("snmp\x00a"); missing {
		t.Fatal("an expired miss was reported")
	}
	if _, missing := c.sizes(); missing != 0 {
		t.Fatalf("misses = %d, want 0", missing)
	}
}

func TestMissesAreBounded(t *testing.T) {
	c, _ := newTestCache()
	c.remember("snmp\x00keep", secretData{values: map[string]string{fieldCommunity: "c"}})
	for i := 0; i < maxMissingEntries+1000; i++ {
		c.markMissing(fmt.Sprintf("snmp\x00flood-%d", i))
	}
	found, missing := c.sizes()
	if missing > maxMissingEntries {
		t.Fatalf("misses = %d, the bound is %d", missing, maxMissingEntries)
	}
	// Found secrets are never reclaimed by this: they carry an outage.
	if _, ok := c.stale("snmp\x00keep"); !ok || found != 1 {
		t.Fatalf("a found secret was lost (found=%d)", found)
	}
	// A miss that did not fit is not remembered, so it is read again.
	if _, _, remembered := c.fresh(fmt.Sprintf("snmp\x00flood-%d", maxMissingEntries+999)); remembered {
		t.Fatal("a miss beyond the bound was remembered")
	}
}

func TestOldFoundSecretsSurviveTheMissSweep(t *testing.T) {
	c, clk := newTestCache()
	c.remember("snmp\x00dev", secretData{values: map[string]string{fieldCommunity: "c"}})
	clk.advance(10 * foundTTL) // long past its TTL
	for i := 0; i < 10; i++ {
		c.markMissing(fmt.Sprintf("snmp\x00m-%d", i))
	}
	clk.advance(missingTTL + time.Second)
	c.markMissing("snmp\x00sweep")
	if _, ok := c.stale("snmp\x00dev"); !ok {
		t.Fatal("an old found secret was swept: it is what an outage falls back on")
	}
}

type applyResult struct {
	community string
	err       error
}

// A shared read belongs to nobody: when the caller that started it goes away,
// a caller that joined it still gets the secret.
func TestSharedReadSurvivesTheFirstCallerCancelling(t *testing.T) {
	reader := newFake()
	reader.set("10.1.2.3", full("dev"))
	reader.delay = 200 * time.Millisecond
	p := newProvider(t, reader, nil)

	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	resultA := make(chan applyResult, 1)
	go func() {
		_, err := p.Apply(ctxA, sub("10.1.2.3"), v2c)
		resultA <- applyResult{err: err}
	}()
	waitFor(t, func() bool { return reader.count("10.1.2.3") == 1 })

	resultB := make(chan applyResult, 1)
	go func() {
		got, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
		r := applyResult{err: err}
		if got != nil {
			r.community = string(got.Community)
		}
		resultB <- r
	}()
	time.Sleep(30 * time.Millisecond) // B joins the read A started
	cancelA()

	select {
	case r := <-resultA:
		var vaultErr *Error
		if !errors.As(r.err, &vaultErr) || vaultErr.Kind != KindUnavailable {
			t.Fatalf("the caller that left got %v", r.err)
		}
	case <-time.After(time.Second):
		t.Fatal("a caller whose context was cancelled kept waiting")
	}
	select {
	case r := <-resultB:
		if r.err != nil || r.community != "dev-comm" {
			t.Fatalf("the caller that stayed got %q, %v", r.community, r.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the remaining caller never got its answer")
	}
	if n := reader.count("10.1.2.3"); n != 1 {
		t.Fatalf("reads = %d, want 1 shared read", n)
	}
}

// The shared read keeps its own timeout even when the caller has none.
func TestSharedReadIsStillBoundedByTheTimeout(t *testing.T) {
	reader := newFake()
	reader.block = true
	p := newProvider(t, reader, func(s *Settings) { s.Timeout = 80 * time.Millisecond })
	start := time.Now()
	_, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
	if e := vaultError(t, err); e.Kind != KindUnavailable {
		t.Fatalf("err = %+v", e)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
}

func TestSecondLookupAfterACancelledOneStillWorks(t *testing.T) {
	reader := newFake()
	reader.set("10.1.2.3", full("dev"))
	reader.delay = 80 * time.Millisecond
	p := newProvider(t, reader, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Apply(ctx, sub("10.1.2.3"), v2c); err == nil {
		t.Fatal("a cancelled caller got a secret")
	}
	// The read it started finishes in the background and fills the cache.
	waitFor(t, func() bool {
		_, found, _ := p.cache.fresh("snmp\x0010.1.2.3")
		return found
	})
	got, err := p.Apply(context.Background(), sub("10.1.2.3"), v2c)
	if err != nil || got.Community != "dev-comm" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if n := reader.count("10.1.2.3"); n != 1 {
		t.Fatalf("reads = %d, want 1 (the cancelled caller's read was reused)", n)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}
