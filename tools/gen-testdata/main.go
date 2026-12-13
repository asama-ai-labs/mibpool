// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

// Command gen-testdata writes canonical fixtures from raw ones through the normalizer.
//
//	go run ./tools/gen-testdata -all
//	go run ./tools/gen-testdata -vendor dell -module inventory -raw <in.raw.prom> -out <out.prom>
//
// -all regenerates <module>.prom from <module>.raw.prom in every directory under
// fixtures/testdata, picking the vendor pack from the directory name. Run it
// from the repository root after sanitize-fixtures. Never edit a canonical
// fixture by hand.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/asama-ai-labs/mibpool/internal/fixturesan"
	"github.com/asama-ai-labs/mibpool/internal/normalize"
	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

func main() {
	all := flag.Bool("all", false, "regenerate every fixture under -testdata")
	testdata := flag.String("testdata", filepath.Join(fixturesan.FixturesDir("."), "testdata"), "fixture tree for -all (default from $MIBPOOL_FIXTURES)")
	vendor := flag.String("vendor", "", "vendor pack id (dell, hpe, lenovo, dell_os10, raritan_px, ...)")
	module := flag.String("module", "inventory", "client module (inventory, telemetry, pcie)")
	rawPath := flag.String("raw", "", "raw Prometheus text")
	outPath := flag.String("out", "", "canonical output path")
	flag.Parse()

	c, err := normalize.LoadDir("deploy/normalize")
	if err != nil {
		fail(err)
	}
	g := &generator{engine: normalize.NewEngine(c)}
	g.help, g.kinds = catalogMeta(c)

	if *all {
		if err := g.all(*testdata); err != nil {
			fail(err)
		}
		return
	}
	if *vendor == "" || *rawPath == "" || *outPath == "" {
		fail(fmt.Errorf("need -all, or -vendor, -raw and -out"))
	}
	if err := g.one(*vendor, *module, *rawPath, *outPath); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "gen-testdata:", err)
	os.Exit(1)
}

type generator struct {
	engine      *normalize.Engine
	help, kinds map[string]string
}

func (g *generator) all(root string) error {
	raws, err := filepath.Glob(filepath.Join(root, "*", "*", "*.raw.prom"))
	if err != nil {
		return err
	}
	if len(raws) == 0 {
		return fmt.Errorf("no *.raw.prom under %s", root)
	}
	for _, raw := range raws {
		dir := filepath.Dir(raw)
		vendor, ok := fixturesan.FixtureVendor(dir)
		if !ok {
			return fmt.Errorf("%s: no vendor pack for this directory name", dir)
		}
		module := strings.TrimSuffix(filepath.Base(raw), ".raw.prom")
		if err := g.one(vendor, module, raw, filepath.Join(dir, module+".prom")); err != nil {
			return err
		}
	}
	return nil
}

func (g *generator) one(vendor, module, rawPath, outPath string) error {
	f, err := os.Open(rawPath)
	if err != nil {
		return err
	}
	raw, err := promutil.ParseText(f)
	f.Close()
	if err != nil {
		return fmt.Errorf("%s: %w", rawPath, err)
	}
	out, err := g.engine.Normalize(normalize.Request{
		VendorID:     vendor,
		ClientModule: module,
		Identity:     normalize.ExtractIdentity(raw),
		Raw:          raw,
	})
	if err != nil {
		return fmt.Errorf("%s: %w", rawPath, err)
	}
	b, err := promutil.EncodeText(out, g.help, g.kinds)
	if err != nil {
		return err
	}
	if err := os.WriteFile(outPath, b, 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %d series to %s\n", len(out), outPath)
	return nil
}

func catalogMeta(c *normalize.Catalog) (help, kinds map[string]string) {
	help = map[string]string{}
	kinds = map[string]string{}
	for name, def := range c.Metrics {
		if h := strings.TrimSpace(def.Help); h != "" {
			help[name] = h
		}
		if def.Kind != "" {
			kinds[name] = def.Kind
		}
	}
	return help, kinds
}
