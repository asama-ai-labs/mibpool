// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize

import (
	"reflect"
	"testing"
)

func TestVendorCandidatesOrder(t *testing.T) {
	pack := func(fallback int, req string, prefixes ...string) *VendorPack {
		return &VendorPack{Profile: Profile{SysObjectIDs: prefixes, RequiresOID: req, Fallback: fallback}}
	}
	c := &Catalog{Vendors: map[string]*VendorPack{
		"liebert_pdu":    pack(0, "1.3.6.1.4.1.476.1.42.3.8", "1.3.6.1.4.1.476.1.42"),
		"liebert_ups":    pack(0, "1.3.6.1.4.1.476.1.42.3.5", "1.3.6.1.4.1.476.1.42"),
		"liebert_old":    pack(0, "", "1.3.6.1.4.1.476"),
		"ups_generic":    pack(10, "1.3.6.1.2.1.33.1.1"),
		"switch_generic": pack(20, "1.3.6.1.2.1.17.1.1"),
		"other":          pack(0, "", "1.3.6.1.4.1.9"),
	}}
	got := c.VendorCandidates("1.3.6.1.4.1.476.1.42.4.3.1")
	want := []string{"liebert_pdu", "liebert_ups", "liebert_old", "ups_generic", "switch_generic"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("liebert: got %v, want %v", got, want)
	}
	got = c.VendorCandidates("1.3.6.1.4.1.99999.1")
	want = []string{"ups_generic", "switch_generic"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unknown: got %v, want %v", got, want)
	}
}

func TestFallbackNeedsRequiresOID(t *testing.T) {
	c := &Catalog{Vendors: map[string]*VendorPack{"g": {Profile: Profile{Fallback: 1}}}}
	if err := c.validate(); err == nil {
		t.Fatal("fallback without requires_oid accepted")
	}
}
