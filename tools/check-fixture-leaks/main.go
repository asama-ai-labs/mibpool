// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

// Command check-fixture-leaks fails when a fixture still holds an identifier.
//
//	go run ./tools/check-fixture-leaks [-state DIR] [-deny FILE] [-text DIR]... [-json OUT] [path ...]
//
// With no path it checks fixtures/testdata and snmp-replay/walks. Exit status 0
// means no findings. Each finding prints the check, file, line and label name,
// and at most the first three characters of a value.
//
// -state DIR also reports identifiers saved by sanitize-fixtures (S-KNOWN);
// it defaults to $MIBPOOL_SANITIZE_STATE when that is set.
// -deny FILE lists terms, one per line, that must appear nowhere: site,
// customer and lab names. Keep that file outside the public repository.
// -text DIR scans every text file under DIR (docs, code, configs) for the deny
// terms and, with -state, the saved identifiers; it can be repeated.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/asama-ai-labs/mibpool/internal/fixturesan"
)

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func main() {
	stateDir := flag.String("state", os.Getenv(fixturesan.StateEnv), "sanitizer state directory (enables S-KNOWN)")
	denyFile := flag.String("deny", "", "file of deny-list terms, one per line")
	jsonOut := flag.String("json", "", "also write findings as JSON")
	var textRoots multi
	flag.Var(&textRoots, "text", "scan text files under this directory for deny terms and saved identifiers (repeatable)")
	flag.Parse()

	findings, err := run(*stateDir, *denyFile, textRoots, flag.Args())
	if err != nil {
		fmt.Fprintln(os.Stderr, "check-fixture-leaks:", err)
		os.Exit(2)
	}
	counts := map[string]int{}
	for _, f := range findings {
		fmt.Println(f)
		counts[f.Check]++
	}
	var parts []string
	for k, n := range counts {
		parts = append(parts, fmt.Sprintf("%s %d", k, n))
	}
	sort.Strings(parts)
	summary := fmt.Sprintf("%d finding(s)", len(findings))
	if len(parts) > 0 {
		summary += ": " + strings.Join(parts, ", ")
	}
	if *stateDir == "" {
		summary += " (S-KNOWN skipped: no -state)"
	}
	if *denyFile == "" {
		summary += " (S-DENY skipped: no -deny)"
	}
	fmt.Println(summary)
	if *jsonOut != "" {
		b, _ := json.MarshalIndent(findings, "", "  ")
		if err := os.WriteFile(*jsonOut, append(b, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "check-fixture-leaks:", err)
			os.Exit(2)
		}
	}
	if len(findings) > 0 {
		os.Exit(1)
	}
}

func run(stateDir, denyFile string, textRoots, roots []string) ([]fixturesan.Finding, error) {
	c := &fixturesan.Checker{}
	if stateDir != "" {
		st, err := fixturesan.LoadState(stateDir)
		if err != nil {
			return nil, err
		}
		c.Known = fixturesan.New(st)
	}
	if denyFile != "" {
		terms, err := readTerms(denyFile)
		if err != nil {
			return nil, err
		}
		c.Deny = terms
	}
	if len(roots) == 0 {
		roots = fixturesan.DefaultRoots
	}
	files, err := fixturesan.Files(roots)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no fixture files under %v", roots)
	}
	var out []fixturesan.Finding
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		out = append(out, c.CheckFile(f, fixturesan.FormatOf(f), b)...)
	}
	for _, root := range textRoots {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				switch d.Name() {
				case ".git", ".cache", "vendor", "node_modules", ".venv":
					return filepath.SkipDir
				}
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil || bytes.IndexByte(b, 0) >= 0 { // skip binaries
				return nil
			}
			out = append(out, c.CheckText(path, b)...)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func readTerms(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var terms []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		t := strings.TrimSpace(sc.Text())
		if t != "" && !strings.HasPrefix(t, "#") {
			terms = append(terms, t)
		}
	}
	return terms, sc.Err()
}
