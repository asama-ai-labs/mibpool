// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asama-ai-labs/mibpool/internal/fixturesan"
	"github.com/asama-ai-labs/mibpool/internal/normalize"
	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

func TestGoldenTelemetryCanon(t *testing.T) {
	root := repoRoot(t)
	cases := []struct {
		vendor, raw, want string
	}{
		{"dell", "fixtures/testdata/server/dell-poweredge-r630/telemetry.raw.prom", "fixtures/testdata/server/dell-poweredge-r630/telemetry.prom"},
		{"hpe", "fixtures/testdata/server/hpe-proliant-dl380-gen10/telemetry.raw.prom", "fixtures/testdata/server/hpe-proliant-dl380-gen10/telemetry.prom"},
		{"lenovo", "fixtures/testdata/server/lenovo-thinksystem-sr630-v2/telemetry.raw.prom", "fixtures/testdata/server/lenovo-thinksystem-sr630-v2/telemetry.prom"},
	}
	catalog, err := normalize.LoadDir(filepath.Join(root, "deploy", "normalize"))
	if err != nil {
		t.Fatal(err)
	}
	engine := normalize.NewEngine(catalog)
	for _, tc := range cases {
		raw := loadTestdataFixture(t, tc.raw)
		identity := normalize.ExtractIdentity(raw)
		switch tc.vendor {
		case "hpe":
			identity.ProductName = "ProLiant DL380 Gen10"
		case "lenovo":
			identity.ProductName = "ThinkSystem SR630 V2"
		}
		out, err := engine.Normalize(normalize.Request{
			VendorID:     tc.vendor,
			ClientModule: "telemetry",
			Identity:     identity,
			Raw:          raw,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.vendor, err)
		}
		help, kinds := map[string]string{}, map[string]string{}
		for name, def := range catalog.Metrics {
			if h := strings.TrimSpace(def.Help); h != "" {
				help[name] = h
			}
			if def.Kind != "" {
				kinds[name] = def.Kind
			}
		}
		body, err := promutil.EncodeText(out, help, kinds)
		if err != nil {
			t.Fatal(err)
		}
		wantPath := fixturesan.FixturePath(root, tc.want)
		if os.Getenv("UPDATE_GOLDEN") == "1" {
			if err := os.WriteFile(wantPath, body, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(wantPath)
		if err != nil {
			t.Fatalf("missing golden %s (run UPDATE_GOLDEN=1 go test ./internal/normalize/...)", wantPath)
		}
		if string(want) != string(body) {
			t.Fatalf("golden mismatch for %s\n--- got ---\n%s\n--- want ---\n%s", tc.vendor, truncate(string(body), 500), truncate(string(want), 500))
		}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// TestGoldenAllFixtures checks every canonical fixture against its raw file, as
// tools/gen-testdata -all writes it. Regenerate with that command; never edit
// a canonical fixture by hand.
func TestGoldenAllFixtures(t *testing.T) {
	root := repoRoot(t)
	fixtures := fixturesan.FixturesDir(root)
	raws, err := filepath.Glob(filepath.Join(fixtures, "testdata", "*", "*", "*.raw.prom"))
	if err != nil {
		t.Fatal(err)
	}
	if len(raws) == 0 {
		t.Skip("fixtures submodule not checked out")
	}
	catalog, err := normalize.LoadDir(filepath.Join(root, "deploy", "normalize"))
	if err != nil {
		t.Fatal(err)
	}
	engine := normalize.NewEngine(catalog)
	help, kinds := map[string]string{}, map[string]string{}
	for name, def := range catalog.Metrics {
		if h := strings.TrimSpace(def.Help); h != "" {
			help[name] = h
		}
		if def.Kind != "" {
			kinds[name] = def.Kind
		}
	}
	for _, rawPath := range raws {
		dir := filepath.Dir(rawPath)
		module := strings.TrimSuffix(filepath.Base(rawPath), ".raw.prom")
		wantPath := filepath.Join(dir, module+".prom")
		rel, _ := filepath.Rel(fixtures, wantPath)
		t.Run(rel, func(t *testing.T) {
			vendor, ok := fixturesan.FixtureVendor(dir)
			if !ok {
				t.Fatalf("no vendor pack for %s; add it to fixturesan.FixtureVendor", dir)
			}
			raw := loadTestdataFixture(t, rawPath)
			out, err := engine.Normalize(normalize.Request{
				VendorID:     vendor,
				ClientModule: module,
				Identity:     normalize.ExtractIdentity(raw),
				Raw:          raw,
			})
			if err != nil {
				t.Fatal(err)
			}
			body, err := promutil.EncodeText(out, help, kinds)
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile(wantPath)
			if err != nil {
				t.Fatalf("missing %s (run go run ./tools/gen-testdata -all)", rel)
			}
			if string(want) != string(body) {
				t.Fatalf("%s is out of date; run go run ./tools/gen-testdata -all", rel)
			}
		})
	}
}
