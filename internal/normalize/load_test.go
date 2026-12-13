// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize_test

import (
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/normalize"
)

func TestVendorForSysObjectID(t *testing.T) {
	c := &normalize.Catalog{
		Vendors: map[string]*normalize.VendorPack{
			"dell": {Profile: normalize.Profile{SysObjectIDs: []string{"1.3.6.1.4.1.674.10892"}}},
			"hpe":  {Profile: normalize.Profile{SysObjectIDs: []string{"1.3.6.1.4.1.232"}}},
			"lenovo": {
				Profile: normalize.Profile{SysObjectIDs: []string{"1.3.6.1.4.1.19046"}},
			},
		},
	}

	tests := []struct {
		oid    string
		vendor string
		ok     bool
	}{
		{oid: "1.3.6.1.4.1.674.10892.5", vendor: "dell", ok: true},
		{oid: ".1.3.6.1.4.1.232.9.4.11", vendor: "hpe", ok: true},
		{oid: "1.3.6.1.4.1.19046.11.1", vendor: "lenovo", ok: true},
		{oid: "1.3.6.1.4.1.99999", vendor: "", ok: false},
	}

	for _, tc := range tests {
		vendor, ok := c.VendorForSysObjectID(tc.oid)
		if ok != tc.ok || vendor != tc.vendor {
			t.Fatalf("VendorForSysObjectID(%q) = (%q, %v), want (%q, %v)", tc.oid, vendor, ok, tc.vendor, tc.ok)
		}
	}
}
