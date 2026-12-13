// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package discover

import (
	"context"
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/normalize"
)

func TestMergeIdentityPrefersScraped(t *testing.T) {
	probed := normalize.Identity{ProductName: "Probed", MachineType: "A", SerialNumber: "S1"}
	scraped := normalize.Identity{ProductName: "Scraped", SerialNumber: "S2"}
	got := MergeIdentity(probed, scraped)
	if got.ProductName != "Scraped" || got.MachineType != "A" || got.SerialNumber != "S2" {
		t.Fatalf("MergeIdentity() = %+v", got)
	}
}

func TestResolverCacheHit(t *testing.T) {
	r := NewResolver(&normalize.Catalog{Vendors: map[string]*normalize.VendorPack{}})
	key := cacheKey("10.0.0.1", "v2c", "")
	r.mu.Lock()
	r.cache[key] = Result{VendorID: "dell", Identity: normalize.Identity{ProductName: "PowerEdge R740"}}
	r.mu.Unlock()

	res, err := r.Resolve(context.Background(), "10.0.0.1", "v2c", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.VendorID != "dell" || res.Identity.ProductName != "PowerEdge R740" {
		t.Fatalf("Resolve() = %+v", res)
	}
}
