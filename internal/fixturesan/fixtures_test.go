// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package fixturesan

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCheckedInFixturesAreSanitized runs the release check on the fixture
// trees when they are checked out. It needs no state: S-RESAN fails for any
// value a rule would still change, which is what an unsanitized capture has.
func TestCheckedInFixturesAreSanitized(t *testing.T) {
	root := filepath.Join("..", "..")
	var roots []string
	for _, r := range DefaultRoots {
		roots = append(roots, FixturePath(root, r))
	}
	files, err := Files(roots)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Skip("fixture submodules not checked out")
	}
	c := &Checker{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, finding := range c.CheckFile(f, FormatOf(f), b) {
			t.Errorf("%s (run go run ./tools/sanitize-fixtures)", finding)
		}
	}
}
