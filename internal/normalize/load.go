// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"go.yaml.in/yaml/v2"
)

// LoadDir loads shared enums plus per-class metrics and vendor packs from:
//
//	{dir}/enums.yaml
//	{dir}/classes/{server|switch|pdu}/metrics.yaml
//	{dir}/classes/{class}/vendors/{vendor}/...
func LoadDir(dir string) (*Catalog, error) {
	enumsPath := filepath.Join(dir, "enums.yaml")
	enums, err := loadEnums(enumsPath)
	if err != nil {
		return nil, err
	}

	classesDir := filepath.Join(dir, "classes")
	entries, err := os.ReadDir(classesDir)
	if err != nil {
		return nil, fmt.Errorf("read classes dir: %w", err)
	}

	catalog := &Catalog{
		Metrics:     map[string]MetricDef{},
		Enums:       enums,
		Vendors:     map[string]*VendorPack{},
		Models:      map[string][]ModelOverlay{},
		MetricClass: map[string]string{},
		VendorClass: map[string]string{},
	}

	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), "_") {
			continue
		}
		classID := e.Name()
		classDir := filepath.Join(classesDir, classID)
		if err := loadClass(catalog, classDir, classID, enums); err != nil {
			return nil, fmt.Errorf("class %s: %w", classID, err)
		}
	}

	if err := catalog.validate(); err != nil {
		return nil, err
	}
	return catalog, nil
}

func loadClass(catalog *Catalog, classDir, classID string, globalEnums EnumTables) error {
	classEnums := cloneEnumTables(globalEnums)
	enumsPath := filepath.Join(classDir, "enums.yaml")
	if st, err := os.Stat(enumsPath); err == nil && !st.IsDir() {
		extra, err := loadEnums(enumsPath)
		if err != nil {
			return err
		}
		mergeEnumTables(classEnums, extra)
		mergeEnumTables(catalog.Enums, extra)
	}

	metricsPath := filepath.Join(classDir, "metrics.yaml")
	if st, err := os.Stat(metricsPath); err == nil && !st.IsDir() {
		metrics, err := loadMetrics(metricsPath)
		if err != nil {
			return err
		}
		for name, def := range metrics {
			if _, exists := catalog.Metrics[name]; exists {
				return fmt.Errorf("duplicate canonical metric %q (also in class %s)", name, catalog.MetricClass[name])
			}
			catalog.Metrics[name] = def
			catalog.MetricClass[name] = classID
		}
	}

	vendorsDir := filepath.Join(classDir, "vendors")
	entries, err := os.ReadDir(vendorsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read vendors dir: %w", err)
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), "_") {
			continue
		}
		vendorID := e.Name()
		if _, exists := catalog.Vendors[vendorID]; exists {
			return fmt.Errorf("duplicate vendor %q (also in class %s)", vendorID, catalog.VendorClass[vendorID])
		}
		pack, err := loadVendorPack(classDir, vendorsDir, vendorID, classEnums)
		if err != nil {
			return fmt.Errorf("vendor %s: %w", vendorID, err)
		}
		pack.Class = classID
		catalog.Vendors[vendorID] = pack
		catalog.VendorClass[vendorID] = classID
	}

	globalModelsDir := filepath.Join(classDir, "models")
	if st, err := os.Stat(globalModelsDir); err == nil && st.IsDir() {
		overlays, err := loadModelOverlays(globalModelsDir)
		if err != nil {
			return err
		}
		key := classID + "/_global"
		catalog.Models[key] = append(catalog.Models[key], overlays...)
	}
	return nil
}

func loadMetrics(path string) (map[string]MetricDef, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Metrics map[string]MetricDef `yaml:"metrics"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if doc.Metrics == nil {
		doc.Metrics = map[string]MetricDef{}
	}
	return doc.Metrics, nil
}

func loadEnums(path string) (EnumTables, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		Enums EnumTables `yaml:"enums"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if doc.Enums == nil {
		doc.Enums = EnumTables{}
	}
	return doc.Enums, nil
}

func loadVendorPack(classDir, vendorsDir, vendorID string, globalEnums EnumTables) (*VendorPack, error) {
	root := filepath.Join(vendorsDir, vendorID)
	profile, err := loadProfile(filepath.Join(root, "profile.yaml"))
	if err != nil {
		return nil, err
	}
	profile.Vendor = vendorID
	vendorEnums := cloneEnumTables(globalEnums)
	if raw, err := os.ReadFile(filepath.Join(root, "enums.yaml")); err == nil {
		var doc struct {
			Enums EnumTables `yaml:"enums"`
		}
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			return nil, err
		}
		mergeEnumTables(vendorEnums, doc.Enums)
	}
	telemetry, err := loadModulePack(classDir, filepath.Join(root, "telemetry.yaml"))
	if err != nil {
		return nil, err
	}
	inventory, err := loadModulePack(classDir, filepath.Join(root, "inventory.yaml"))
	if err != nil {
		return nil, err
	}
	models, err := loadModelOverlays(filepath.Join(root, "models"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return &VendorPack{
		ID:        vendorID,
		Profile:   profile,
		Enums:     vendorEnums,
		Telemetry: telemetry,
		Inventory: inventory,
		Models:    models,
	}, nil
}

func loadProfile(path string) (Profile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Profile{}, err
	}
	var p Profile
	if err := yaml.Unmarshal(raw, &p); err != nil {
		return Profile{}, err
	}
	return p, nil
}

// loadModulePack reads a vendor module file and merges the shared mapping
// files it includes. Included files cannot include others.
func loadModulePack(classDir, path string) (ModulePack, error) {
	m, err := readModulePack(path)
	if err != nil {
		return ModulePack{}, err
	}
	merged := map[string]Mapping{}
	for _, inc := range m.Include {
		incPath := filepath.Join(classDir, filepath.FromSlash(inc))
		shared, err := readModulePack(incPath)
		if err != nil {
			return ModulePack{}, fmt.Errorf("%s: include %s: %w", filepath.Base(path), inc, err)
		}
		if len(shared.Include) > 0 {
			return ModulePack{}, fmt.Errorf("%s: included file %s has its own include", filepath.Base(path), inc)
		}
		for name, mapping := range shared.Mappings {
			merged[name] = mapping
		}
	}
	for name, mapping := range m.Mappings {
		merged[name] = mapping
	}
	m.Mappings = merged
	return m, nil
}

func readModulePack(path string) (ModulePack, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ModulePack{}, err
	}
	var m ModulePack
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return ModulePack{}, err
	}
	if m.Mappings == nil {
		m.Mappings = map[string]Mapping{}
	}
	return m, nil
}

func loadModelOverlays(dir string) ([]ModelOverlay, error) {
	st, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []ModelOverlay
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var o ModelOverlay
		if err := yaml.Unmarshal(raw, &o); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		out = append(out, o)
	}
	return out, nil
}

func (c *Catalog) validate() error {
	for vendorID, pack := range c.Vendors {
		if pack.Profile.Fallback < 0 {
			return fmt.Errorf("vendor %s: fallback must be positive", vendorID)
		}
		if pack.Profile.Fallback > 0 && strings.TrimSpace(pack.Profile.RequiresOID) == "" {
			return fmt.Errorf("vendor %s: a fallback pack needs requires_oid", vendorID)
		}
		for _, mod := range []ModulePack{pack.Telemetry, pack.Inventory} {
			for target, mapping := range mod.Mappings {
				if _, ok := c.Metrics[target]; !ok {
					return fmt.Errorf("vendor %s: unknown canonical metric %q", vendorID, target)
				}
				if err := validateSources(mapping.Sources); err != nil {
					return fmt.Errorf("vendor %s metric %s: %w", vendorID, target, err)
				}
				if err := validateJoinInfo(mapping.JoinInfo); err != nil {
					return fmt.Errorf("vendor %s metric %s: %w", vendorID, target, err)
				}
				if class := c.MetricClass[target]; class != "" && pack.Class != "" && class != pack.Class {
					return fmt.Errorf("vendor %s (class %s): metric %q belongs to class %s", vendorID, pack.Class, target, class)
				}
			}
		}
		for _, overlay := range pack.Models {
			for target, m := range overlay.Overrides {
				if _, ok := c.Metrics[target]; !ok {
					return fmt.Errorf("vendor %s model overlay: unknown canonical metric %q", vendorID, target)
				}
				if err := validateSources(m.Sources); err != nil {
					return fmt.Errorf("vendor %s model overlay metric %s: %w", vendorID, target, err)
				}
			}
		}
	}
	for key, overlays := range c.Models {
		for _, overlay := range overlays {
			for target, m := range overlay.Overrides {
				if err := validateSources(m.Sources); err != nil {
					return fmt.Errorf("model overlay %s metric %s: %w", key, target, err)
				}
			}
		}
	}
	return nil
}

func validateJoinInfo(ji *JoinInfo) error {
	if ji == nil {
		return nil
	}
	for _, d := range ji.DecodeOctets {
		if d.Label == "" || d.TypeFrom == "" {
			return fmt.Errorf("decode_octets needs label and type_from")
		}
	}
	for _, ex := range ji.Extract {
		if ex.Label == "" || ex.From == "" {
			return fmt.Errorf("extract needs label and from")
		}
		re, err := compileExtract(ex.Regex)
		if err != nil {
			return fmt.Errorf("extract %s: %w", ex.Label, err)
		}
		if re.NumSubexp() < 1 {
			return fmt.Errorf("extract %s: regex needs a capture group", ex.Label)
		}
	}
	return nil
}

func validateSources(sources []Source) error {
	for _, src := range sources {
		for _, t := range src.Transforms {
			if t.TemperatureUnitMetric != "" && t.FahrenheitValue == "" {
				return fmt.Errorf("%s: temperature_unit_metric needs fahrenheit_value", src.Metric)
			}
			if t.FahrenheitValue != "" && t.TemperatureUnitMetric == "" {
				return fmt.Errorf("%s: fahrenheit_value needs temperature_unit_metric", src.Metric)
			}
			if t.DecimalDigitsDefault != nil && t.DecimalDigitsMetric == "" {
				return fmt.Errorf("%s: decimal_digits_default needs decimal_digits_metric", src.Metric)
			}
			if d := t.DecimalDigitsDefault; d != nil && (*d < 0 || *d > 9) {
				return fmt.Errorf("%s: decimal_digits_default must be 0..9", src.Metric)
			}
		}
		for label, fb := range src.LabelFallbacks {
			if fb.Metric == "" {
				return fmt.Errorf("%s: label_fallbacks.%s needs metric", src.Metric, label)
			}
		}
	}
	return nil
}

func cloneEnumTables(in EnumTables) EnumTables {
	out := EnumTables{}
	for k, v := range in {
		out[k] = map[string]string{}
		for kk, vv := range v {
			out[k][kk] = vv
		}
	}
	return out
}

func mergeEnumTables(dst, src EnumTables) {
	for table, m := range src {
		if dst[table] == nil {
			dst[table] = map[string]string{}
		}
		for k, v := range m {
			dst[table][k] = v
		}
	}
}

func (c *Catalog) VendorForSysObjectID(oid string) (string, bool) {
	oid = strings.TrimPrefix(strings.TrimSpace(oid), ".")
	if oid == "" {
		return "", false
	}
	bestVendor := ""
	bestLen := 0
	for vendorID, pack := range c.Vendors {
		for _, prefix := range pack.Profile.SysObjectIDs {
			p := strings.TrimPrefix(strings.TrimSpace(prefix), ".")
			if p == "" {
				continue
			}
			if oidHasPrefix(oid, p) && len(p) > bestLen {
				bestVendor = vendorID
				bestLen = len(p)
			}
		}
	}
	return bestVendor, bestVendor != ""
}

// VendorCandidates lists the packs to try for a sysObjectID, best first:
// packs whose sysObjectID prefix matches, longest prefix first, then the
// fallback packs in their Fallback order. The caller picks the first one
// whose RequiresOID answers (or that has none).
func (c *Catalog) VendorCandidates(sysObjectID string) []string {
	oid := strings.TrimPrefix(strings.TrimSpace(sysObjectID), ".")
	type cand struct {
		id    string
		score int
	}
	var matched, fallbacks []cand
	for vendorID, pack := range c.Vendors {
		best := 0
		for _, prefix := range pack.Profile.SysObjectIDs {
			p := strings.TrimPrefix(strings.TrimSpace(prefix), ".")
			if p != "" && oidHasPrefix(oid, p) && len(p) > best {
				best = len(p)
			}
		}
		if best > 0 {
			matched = append(matched, cand{vendorID, best})
		}
		if pack.Profile.Fallback > 0 {
			fallbacks = append(fallbacks, cand{vendorID, pack.Profile.Fallback})
		}
	}
	sort.Slice(matched, func(i, j int) bool {
		if matched[i].score != matched[j].score {
			return matched[i].score > matched[j].score
		}
		return matched[i].id < matched[j].id
	})
	sort.Slice(fallbacks, func(i, j int) bool {
		if fallbacks[i].score != fallbacks[j].score {
			return fallbacks[i].score < fallbacks[j].score
		}
		return fallbacks[i].id < fallbacks[j].id
	})
	out := make([]string, 0, len(matched)+len(fallbacks))
	seen := map[string]bool{}
	for _, list := range [][]cand{matched, fallbacks} {
		for _, c := range list {
			if !seen[c.id] {
				seen[c.id] = true
				out = append(out, c.id)
			}
		}
	}
	return out
}

func (c *Catalog) VendorForAuth(auth string) (string, bool) {
	for id, pack := range c.Vendors {
		for _, a := range pack.Profile.Auths {
			if a == auth {
				return id, true
			}
		}
	}
	return "", false
}

func (c *Catalog) SNMPModule(vendorID, clientModule string) (string, error) {
	pack, ok := c.Vendors[vendorID]
	if !ok {
		return "", fmt.Errorf("unknown vendor %q", vendorID)
	}
	name, ok := pack.Profile.Modules[clientModule]
	if !ok {
		return "", fmt.Errorf("unknown client module %q for vendor %q", clientModule, vendorID)
	}
	return name, nil
}

func (c *Catalog) CoverageReport() map[string]map[string]bool {
	report := map[string]map[string]bool{}
	for name, metricClass := range c.MetricClass {
		for vendorID, pack := range c.Vendors {
			if pack.Class != metricClass {
				continue
			}
			if report[vendorID] == nil {
				report[vendorID] = map[string]bool{}
			}
			report[vendorID][name] = pack.hasMapping(name)
		}
	}
	return report
}

func (p *VendorPack) hasMapping(name string) bool {
	if _, ok := p.Telemetry.Mappings[name]; ok {
		return true
	}
	if _, ok := p.Inventory.Mappings[name]; ok {
		return true
	}
	for _, m := range p.Models {
		if _, ok := m.Overrides[name]; ok {
			return true
		}
	}
	return false
}

func mergeMappings(base map[string]Mapping, overlay map[string]Mapping) map[string]Mapping {
	out := map[string]Mapping{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range overlay {
		out[k] = v
	}
	return out
}

// oidHasPrefix reports whether oid is prefix or lies under it, comparing
// whole components: 1.3.6.1.4.1.9 does not match 1.3.6.1.4.1.99.
func oidHasPrefix(oid, prefix string) bool {
	return oid == prefix || strings.HasPrefix(oid, prefix+".")
}
