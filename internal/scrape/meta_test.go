// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package scrape_test

import (
	"testing"
	"time"

	"github.com/asama-ai-labs/mibpool/internal/promutil"
	"github.com/asama-ai-labs/mibpool/internal/scrape"
)

func TestExtractMeta(t *testing.T) {
	raw := []promutil.Series{
		{Name: "systemModelName", Value: 1},
		{Name: "snmp_scrape_duration_seconds", Labels: map[string]string{"module": "server_dell_inventory"}, Value: 120.5},
		{Name: "snmp_scrape_walk_duration_seconds", Labels: map[string]string{"module": "server_dell_inventory"}, Value: 118.2},
	}
	meta := scrape.ExtractMeta(raw)
	if len(meta) != 2 {
		t.Fatalf("ExtractMeta() len = %d, want 2", len(meta))
	}
	if meta[0].Name != "snmp_scrape_duration_seconds" || meta[0].Value != 120.5 {
		t.Fatalf("unexpected meta[0]: %+v", meta[0])
	}
}

func TestAppendMetaIncludesRequestDuration(t *testing.T) {
	raw := []promutil.Series{
		{Name: "snmp_scrape_duration_seconds", Labels: map[string]string{"module": "server_dell_inventory"}, Value: 90},
	}
	out := scrape.AppendMeta(nil, raw, "inventory", "server_dell_inventory", "dell", 95*time.Second)
	if len(out) != 2 {
		t.Fatalf("AppendMeta() len = %d, want 2", len(out))
	}
	if out[1].Name != "mibpool_request_duration_seconds" || out[1].Value != 95 {
		t.Fatalf("unexpected request duration: %+v", out[1])
	}
}
