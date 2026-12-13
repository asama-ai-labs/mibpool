// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package fixturesan

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// StateEnv names the directory that keeps the real identifiers a sanitize run
// replaced. It must be outside every git work tree.
const StateEnv = "MIBPOOL_SANITIZE_STATE"

const stateFile = "identifiers.json"

// State maps each real identifier to its placeholder. The same real value gets
// the same placeholder in every file, so raw and canonical fixtures, PDU walks
// and the series that join on a serial or MAC stay consistent.
//
// The map holds real identifiers. It is saved only under a directory outside
// every git work tree, and never printed.
type State struct {
	Version  int               `json:"version"`
	Counters map[Class]int     `json:"counters"`
	Values   map[string]string `json:"values"` // key: class + "\x00" + canonical core

	dir   string
	dirty bool
	cores map[string]entry
}

// NewState returns an empty, unsaved state.
func NewState() *State {
	return &State{Version: 1, Counters: map[Class]int{}, Values: map[string]string{}}
}

// DefaultStateDir is $MIBPOOL_SANITIZE_STATE, else <user cache>/mibpool-sanitize.
func DefaultStateDir() (string, error) {
	if dir := os.Getenv(StateEnv); dir != "" {
		return dir, nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "mibpool-sanitize"), nil
}

// LoadState reads dir/identifiers.json, or returns an empty state bound to dir.
// It refuses a dir inside a git work tree.
func LoadState(dir string) (*State, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if top, ok := gitWorkTree(abs); ok {
		return nil, fmt.Errorf("state directory %s is inside the git work tree %s; choose a directory outside every repository", abs, top)
	}
	st := NewState()
	st.dir = abs
	b, err := os.ReadFile(filepath.Join(abs, stateFile))
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, st); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(abs, stateFile), err)
	}
	if st.Counters == nil {
		st.Counters = map[Class]int{}
	}
	if st.Values == nil {
		st.Values = map[string]string{}
	}
	return st, nil
}

// Save writes the state when it changed. A state without a directory is not saved.
func (s *State) Save() error {
	if s.dir == "" || !s.dirty {
		return nil
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, stateFile+".tmp")
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(s.dir, stateFile)); err != nil {
		return err
	}
	s.dirty = false
	return nil
}

// Len is the number of saved identifiers.
func (s *State) Len() int { return len(s.Values) }

// placeholder returns the placeholder for core in class, assigning the next one
// when the value is new.
func (s *State) placeholder(class Class, core string) string {
	key := string(class) + "\x00" + core
	if p, ok := s.Values[key]; ok {
		return p
	}
	// The same real value seen under another label class keeps one
	// placeholder, when both classes have the same shape (a MAC placeholder
	// cannot stand in for a serial, nor the reverse).
	if e, ok := s.byCore()[core]; ok && hexClass(e.class) == hexClass(class) {
		s.Values[key] = e.placeholder
		s.dirty = true
		return e.placeholder
	}
	s.Counters[class]++
	p := render(class, s.Counters[class])
	s.Values[key] = p
	if _, ok := s.cores[core]; !ok {
		s.cores[core] = entry{class: class, core: core, placeholder: p}
	}
	s.dirty = true
	return p
}

// byCore indexes placeholders by core, whatever their class.
func (s *State) byCore() map[string]entry {
	if s.cores == nil {
		s.cores = map[string]entry{}
		for _, e := range s.entries() {
			if _, ok := s.cores[e.core]; !ok {
				s.cores[e.core] = e
			}
		}
	}
	return s.cores
}

// entries lists (class, core, placeholder) sorted for deterministic matching.
func (s *State) entries() []entry {
	out := make([]entry, 0, len(s.Values))
	for key, p := range s.Values {
		for i := 0; i < len(key); i++ {
			if key[i] == 0 {
				out = append(out, entry{class: Class(key[:i]), core: key[i+1:], placeholder: p})
				break
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].core) != len(out[j].core) {
			return len(out[i].core) > len(out[j].core)
		}
		return out[i].core < out[j].core
	})
	return out
}

type entry struct {
	class       Class
	core        string
	placeholder string
}

// gitWorkTree reports the first ancestor of dir (or dir itself) holding .git.
func gitWorkTree(dir string) (string, bool) {
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d, true
		}
		parent := filepath.Dir(d)
		if parent == d {
			return "", false
		}
		d = parent
	}
}
