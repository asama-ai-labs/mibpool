// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package fixturesan

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DefaultRoots are the fixture trees, relative to the repository root.
var DefaultRoots = []string{"fixtures/testdata", "snmp-replay/walks"}

// FixturesEnv names a fixtures checkout to use instead of <repo>/fixtures, for
// example a larger private corpus. Tests and tools read it. A relative path is
// taken from the repository root, so "../fixtures" works from tests too.
const FixturesEnv = "MIBPOOL_FIXTURES"

// FixturesDir returns the fixtures checkout: $MIBPOOL_FIXTURES when set,
// otherwise <root>/fixtures.
func FixturesDir(root string) string {
	if d := os.Getenv(FixturesEnv); d != "" {
		if !filepath.IsAbs(d) {
			d = filepath.Join(root, d)
		}
		return filepath.Clean(d)
	}
	return filepath.Join(root, "fixtures")
}

// FixturePath resolves a path under the repository root, sending one that
// starts with "fixtures/" to FixturesDir.
func FixturePath(root, rel string) string {
	if rest, ok := strings.CutPrefix(filepath.ToSlash(rel), "fixtures/"); ok {
		return filepath.Join(FixturesDir(root), filepath.FromSlash(rest))
	}
	if filepath.IsAbs(rel) {
		return rel
	}
	return filepath.Join(root, rel)
}

// Files lists the fixture files under roots: Prometheus text first, then
// walks, then snmprec recordings, each sorted, so a run always assigns
// placeholders in the same order.
// A root that does not exist (an uninitialized submodule) is skipped.
func Files(roots []string) ([]string, error) {
	var prom, walks, recs []string
	for _, root := range roots {
		if _, err := os.Stat(root); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			switch FormatOf(path) {
			case FormatProm:
				prom = append(prom, path)
			case FormatWalk:
				walks = append(walks, path)
			case FormatSnmprec:
				recs = append(recs, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(prom)
	sort.Strings(walks)
	sort.Strings(recs)
	return append(append(prom, walks...), recs...), nil
}

// fixtureVendors maps a fixture directory name prefix to its normalize vendor pack.
var fixtureVendors = []struct{ prefix, vendor string }{
	{"dell-os10-", "dell_os10"},
	{"dell-", "dell"},
	{"hpe-", "hpe"},
	{"lenovo-", "lenovo"},
	{"raritan-", "raritan_px"},
	{"panduit-e42", "panduit_pdu"},
	{"panduit-p36", "panduit_g5"},
	{"geist-", "geist_v5"},
}

// FixtureVendor returns the vendor pack for fixtures/testdata/<class>/<dir>.
func FixtureVendor(dir string) (string, bool) {
	name := filepath.Base(dir)
	for _, v := range fixtureVendors {
		if strings.HasPrefix(name, v.prefix) {
			return v.vendor, true
		}
	}
	return "", false
}
