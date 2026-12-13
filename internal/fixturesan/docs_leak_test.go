// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package fixturesan

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var docMAC = regexp.MustCompile(`\b(?:[0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}\b`)

// TestDocsHaveNoRealMACs fails when a document under docs/ holds a MAC address
// that is not a documentation placeholder. The fixture release check does not
// read docs/, and a hand-written inventory page is where a real address slips in.
// Placeholders are locally administered (02:...), all zero, or all ff.
func TestDocsHaveNoRealMACs(t *testing.T) {
	root := filepath.Join("..", "..", "docs")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range docMAC.FindAllString(string(b), -1) {
			l := strings.ToLower(m)
			if strings.HasPrefix(l, "02:") || l == "00:00:00:00:00:00" || l == "ff:ff:ff:ff:ff:ff" {
				continue
			}
			t.Errorf("%s: %s is not a placeholder MAC; use 02:00:00:...", path, m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
