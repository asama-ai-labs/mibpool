// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

// Command sanitize-fixtures removes identifiers from SNMP fixtures in place.
//
//	go run ./tools/sanitize-fixtures [-state DIR] [path ...]
//
// With no path it sanitizes fixtures/testdata and snmp-replay/walks. Run it from
// the repository root on every new capture before anything is committed, then
// regenerate the canonical files with go run ./tools/gen-testdata -all.
//
// The real identifiers it replaces are saved in DIR/identifiers.json (default
// $MIBPOOL_SANITIZE_STATE, else the user cache directory). DIR must be outside
// every git work tree. Keeping it lets a later run give the same placeholders
// and lets check-fixture-leaks find a value that comes back.
//
// -text treats the paths as text files, such as docs that quote a capture, and
// replaces only identifiers the state already holds, with the same placeholders
// the fixtures got.
//
// Only counts are printed, never a value.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/asama-ai-labs/mibpool/internal/fixturesan"
)

func main() {
	stateDir := flag.String("state", "", "state directory (default $"+fixturesan.StateEnv+" or the user cache directory)")
	dryRun := flag.Bool("n", false, "report what would change; write nothing")
	text := flag.Bool("text", false, "the paths are text files (docs, code): replace only identifiers already in the state")
	flag.Parse()
	var err error
	if *text {
		err = runText(*stateDir, *dryRun, flag.Args())
	} else {
		err = run(*stateDir, *dryRun, flag.Args())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "sanitize-fixtures:", err)
		os.Exit(1)
	}
}

func run(stateDir string, dryRun bool, roots []string) error {
	if len(roots) == 0 {
		roots = fixturesan.DefaultRoots
	}
	if stateDir == "" {
		d, err := fixturesan.DefaultStateDir()
		if err != nil {
			return err
		}
		stateDir = d
	}
	st, err := fixturesan.LoadState(stateDir)
	if err != nil {
		return err
	}
	files, err := fixturesan.Files(roots)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no fixture files under %v", roots)
	}
	data := make([][]byte, len(files))
	s := fixturesan.New(st)
	for i, f := range files {
		if data[i], err = os.ReadFile(f); err != nil {
			return err
		}
		s.Collect(fixturesan.FormatOf(f), data[i])
	}
	changed := 0
	for i, f := range files {
		out, keys := s.Rewrite(fixturesan.FormatOf(f), data[i])
		if len(keys) == 0 {
			continue
		}
		changed++
		fmt.Printf("%s: %d label(s) sanitized\n", f, len(keys))
		if !dryRun {
			if err := os.WriteFile(f, out, 0o644); err != nil {
				return err
			}
		}
	}
	if !dryRun {
		if err := st.Save(); err != nil {
			return err
		}
	}
	fmt.Printf("%d file(s) checked, %d changed; %d identifier(s) in the state\n", len(files), changed, st.Len())
	return nil
}

func runText(stateDir string, dryRun bool, paths []string) error {
	if len(paths) == 0 {
		return fmt.Errorf("-text needs file paths")
	}
	if stateDir == "" {
		d, err := fixturesan.DefaultStateDir()
		if err != nil {
			return err
		}
		stateDir = d
	}
	st, err := fixturesan.LoadState(stateDir)
	if err != nil {
		return err
	}
	if st.Len() == 0 {
		return fmt.Errorf("state %s holds no identifiers; sanitize the fixtures first", stateDir)
	}
	s := fixturesan.New(st)
	changed := 0
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out, _ := s.Rewrite(fixturesan.FormatText, b)
		if string(out) == string(b) {
			continue
		}
		changed++
		fmt.Printf("%s: identifiers replaced\n", p)
		if !dryRun {
			if err := os.WriteFile(p, out, 0o644); err != nil {
				return err
			}
		}
	}
	fmt.Printf("%d file(s) checked, %d changed\n", len(paths), changed)
	return nil
}
