// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize

import (
	"encoding/hex"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/asama-ai-labs/mibpool/internal/promutil"
)

type Engine struct {
	catalog *Catalog
}

func NewEngine(catalog *Catalog) *Engine {
	return &Engine{catalog: catalog}
}

type Request struct {
	VendorID     string
	ClientModule string
	Identity     Identity
	Raw          []promutil.Series
}

type Identity struct {
	ProductName  string
	MachineType  string
	SerialNumber string
}

func ExtractIdentity(raw []promutil.Series) Identity {
	id := Identity{}
	for _, s := range raw {
		switch s.Name {
		case "systemModelName":
			id.ProductName = labelOrValue(s, "systemModelName")
		case "cpqSiProductName":
			id.ProductName = labelOrValue(s, "cpqSiProductName")
		case "machineLevelProductName":
			id.ProductName = labelOrValue(s, "machineLevelProductName")
		case "machineLevelVpdMachineType":
			id.MachineType = labelOrValue(s, "machineLevelVpdMachineType")
		case "systemServiceTag":
			id.SerialNumber = labelOrValue(s, "systemServiceTag")
		case "machineLevelSerialNumber":
			id.SerialNumber = labelOrValue(s, "machineLevelSerialNumber")
		}
	}
	return id
}

func labelOrValue(s promutil.Series, key string) string {
	if v, ok := s.Labels[key]; ok && v != "" {
		return v
	}
	if s.Value != 0 && s.Value != 1 {
		return fmt.Sprintf("%v", s.Value)
	}
	return ""
}

func (e *Engine) Normalize(req Request) ([]promutil.Series, error) {
	pack, ok := e.catalog.Vendors[req.VendorID]
	if !ok {
		return nil, fmt.Errorf("unknown vendor %q", req.VendorID)
	}
	var base ModulePack
	switch req.ClientModule {
	case "telemetry":
		base = pack.Telemetry
	case "inventory", "pcie":
		base = pack.Inventory
	default:
		return nil, fmt.Errorf("unknown module %q", req.ClientModule)
	}
	mappings := cloneMappings(base.Mappings)
	for _, overlay := range append(pack.Models, e.catalog.Models["_global"]...) {
		if overlayMatches(overlay, req.Identity) {
			mappings = mergeMappings(mappings, overlay.Overrides)
		}
	}
	index := indexRaw(trimNULLabels(req.Raw))
	var out []promutil.Series
	for target, mapping := range mappings {
		def, ok := e.catalog.Metrics[target]
		if !ok {
			continue
		}
		if mapping.JoinInfo != nil {
			joined, err := e.applyJoinInfo(target, def, mapping.JoinInfo, index, pack.Enums)
			if err != nil {
				return nil, err
			}
			out = append(out, joined...)
			out = append(out, alsoEmitSeries(joined, mapping.AlsoEmit)...)
			continue
		}
		for _, src := range mapping.Sources {
			series, err := e.applySource(target, def, src, index, pack.Enums)
			if err != nil {
				return nil, err
			}
			out = append(out, series...)
			out = append(out, alsoEmitSeries(series, mapping.AlsoEmit)...)
		}
	}
	fillPhaseRatedAmps(out)
	fillSystemVAFromInlet(out)
	fillSystemFromPhases(out)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return labelsKey(out[i].Labels) < labelsKey(out[j].Labels)
	})
	return out, nil
}

// fillSystemRatingBounds splits a dedicated voltage or VA nameplate string, and
// otherwise the combined rating sentence, into plain numbers. A dedicated
// field wins. kVA is stored as VA. A single value sets min and max alike.
func fillSystemRatingBounds(labels map[string]string) {
	if min, max, ok := ratingBounds(labels["rated_voltage"], "V"); ok {
		setLabelIfEmpty(labels, "rated_voltage_min", min)
		setLabelIfEmpty(labels, "rated_voltage_max", max)
	}
	if min, max, ok := ratingBounds(labels["rated_power"], "VA"); ok {
		setLabelIfEmpty(labels, "rated_va_min", min)
		setLabelIfEmpty(labels, "rated_va_max", max)
	}
	delete(labels, "rated_voltage")
	delete(labels, "rated_power")
	for _, part := range strings.Split(labels["rating"], ",") {
		part = strings.TrimSpace(part)
		if labels["rated_amps"] == "" {
			if n, same, ok := ratingBounds(part, "A"); ok && n == same {
				setLabelIfEmpty(labels, "rated_amps", n)
			}
		}
		if labels["rated_voltage_min"] == "" {
			if min, max, ok := ratingBounds(part, "V"); ok {
				setLabelIfEmpty(labels, "rated_voltage_min", min)
				setLabelIfEmpty(labels, "rated_voltage_max", max)
			}
		}
		if labels["rated_va_min"] == "" {
			if min, max, ok := ratingBounds(part, "VA"); ok {
				setLabelIfEmpty(labels, "rated_va_min", min)
				setLabelIfEmpty(labels, "rated_va_max", max)
			}
		}
	}
}

// ratingBounds returns the numeric min and max for want ("V", "A", or "VA").
// A single-value match returns that number twice. The first return is min
// only when the caller asked for amps, in which case max is ignored.
func ratingBounds(raw, want string) (string, string, bool) {
	raw = strings.TrimSpace(raw)
	unit, body, ok := splitRatingUnit(raw)
	if !ok || !ratingUnitWanted(unit, want) {
		return "", "", false
	}
	scale := 1.0
	if unit == "kVA" {
		scale = 1000
	}
	parts := strings.Split(body, "-")
	if len(parts) == 1 {
		n, ok := scaleRatingNumber(parts[0], scale)
		if !ok {
			return "", "", false
		}
		return n, n, true
	}
	if len(parts) != 2 {
		return "", "", false
	}
	min, okMin := scaleRatingNumber(parts[0], scale)
	max, okMax := scaleRatingNumber(parts[1], scale)
	if !okMin || !okMax {
		return "", "", false
	}
	return min, max, true
}

func ratingUnitWanted(unit, want string) bool {
	switch want {
	case "V":
		return unit == "V"
	case "A":
		return unit == "A"
	case "VA":
		return unit == "VA" || unit == "kVA"
	default:
		return false
	}
}

func splitRatingUnit(raw string) (unit, body string, ok bool) {
	for _, suffix := range []string{"kVA", "VA", "kW", "W", "Hz", "V", "A"} {
		if strings.HasSuffix(raw, suffix) && len(raw) > len(suffix) {
			return suffix, raw[:len(raw)-len(suffix)], true
		}
	}
	return "", "", false
}

func scaleRatingNumber(raw string, scale float64) (string, bool) {
	n, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || n <= 0 {
		return "", false
	}
	v := n * scale
	if math.Abs(v-math.Round(v)) < 1e-6 {
		return strconv.FormatInt(int64(math.Round(v)), 10), true
	}
	return strconv.FormatFloat(v, 'f', -1, 64), true
}

func setLabelIfEmpty(labels map[string]string, key, value string) {
	if labels[key] == "" && value != "" {
		labels[key] = value
	}
}

// fillSystemVAFromInlet copies an inlet VA rating onto a system row that has
// no VA nameplate. Every inlet row counts. A missing rating or two different
// ratings leaves the system VA empty.
func fillSystemVAFromInlet(out []promutil.Series) {
	type got struct {
		v   string
		n   int
		bad bool
	}
	byPDU := map[string]*got{}
	for i := range out {
		if out[i].Name != "snmp_pdu_inlet_info" {
			continue
		}
		id := out[i].Labels["pdu_id"]
		cur := byPDU[id]
		if cur == nil {
			cur = &got{}
			byPDU[id] = cur
		}
		cur.n++
		n, err := parseJoinNumber(out[i].Labels["rated_va"])
		if err != nil || n <= 0 {
			cur.bad = true
			continue
		}
		text := formatJoinValue(n)
		if cur.v == "" {
			cur.v = text
		} else if cur.v != text {
			cur.bad = true
		}
	}
	for i := range out {
		if out[i].Name != "snmp_pdu_system_info" {
			continue
		}
		if out[i].Labels["rated_va_min"] != "" || out[i].Labels["rated_va_max"] != "" {
			continue
		}
		va := byPDU[out[i].Labels["pdu_id"]]
		if va == nil || va.n == 0 || va.bad || va.v == "" {
			continue
		}
		out[i].Labels["rated_va_min"] = va.v
		out[i].Labels["rated_va_max"] = va.v
	}
}

// fillSystemFromPhases fills an empty system current from a unanimous phase
// rating, then an empty system voltage from inlet VA and that current when
// the inlet voltage is line-to-neutral. VA / (phase count × amps) is the
// phase voltage. wye and delta multiply that by √3 only when three distinct
// phase ids are present. Fewer phases leave the system voltage empty.
// single_phase keeps the phase voltage.
func fillSystemFromPhases(out []promutil.Series) {
	type phaseSet struct {
		amps  string
		ids   map[string]struct{}
		n     int
		mixed bool
	}
	phases := map[string]*phaseSet{}
	for i := range out {
		if out[i].Name != "snmp_pdu_phase_info" {
			continue
		}
		id := out[i].Labels["pdu_id"]
		ps := phases[id]
		if ps == nil {
			ps = &phaseSet{ids: map[string]struct{}{}}
			phases[id] = ps
		}
		n, err := parseJoinNumber(out[i].Labels["rated_amps"])
		if err != nil || n <= 0 {
			ps.mixed = true
			continue
		}
		v := formatJoinValue(n)
		if ps.amps == "" {
			ps.amps = v
		} else if ps.amps != v {
			ps.mixed = true
		}
		phaseID := out[i].Labels["id"]
		if phaseID == "" {
			ps.mixed = true
			continue
		}
		key := out[i].Labels["inlet_id"] + "/" + phaseID
		if _, ok := ps.ids[key]; ok {
			continue
		}
		ps.ids[key] = struct{}{}
		ps.n++
	}
	type inletSet struct {
		va    string
		vtype string
		itype string
		n     int
		mixed bool
	}
	inlets := map[string]*inletSet{}
	for i := range out {
		if out[i].Name != "snmp_pdu_inlet_info" {
			continue
		}
		id := out[i].Labels["pdu_id"]
		in := inlets[id]
		if in == nil {
			in = &inletSet{}
			inlets[id] = in
		}
		in.n++
		if in.n == 1 {
			in.va = out[i].Labels["rated_va"]
			in.vtype = out[i].Labels["voltage_type"]
			in.itype = out[i].Labels["input_type"]
			continue
		}
		if in.va != out[i].Labels["rated_va"] || in.vtype != out[i].Labels["voltage_type"] || in.itype != out[i].Labels["input_type"] {
			in.mixed = true
		}
	}
	for i := range out {
		if out[i].Name != "snmp_pdu_system_info" {
			continue
		}
		id := out[i].Labels["pdu_id"]
		ps := phases[id]
		if ps == nil || ps.mixed || ps.n == 0 || ps.amps == "" {
			continue
		}
		setLabelIfEmpty(out[i].Labels, "rated_amps", ps.amps)
		if out[i].Labels["rated_voltage_min"] != "" || out[i].Labels["rated_voltage_max"] != "" {
			continue
		}
		in := inlets[id]
		if in == nil || in.mixed || in.n != 1 || in.vtype != "line_to_neutral" || in.va == "" {
			continue
		}
		va, errVA := parseJoinNumber(in.va)
		amps, errA := parseJoinNumber(ps.amps)
		if errVA != nil || errA != nil || va <= 0 || amps <= 0 {
			continue
		}
		if (in.itype == "wye" || in.itype == "delta") && ps.n != 3 {
			continue
		}
		volts := va / (float64(ps.n) * amps)
		if in.itype == "wye" || in.itype == "delta" {
			volts *= math.Sqrt(3)
		}
		volts = math.Round(volts)
		if volts <= 0 {
			continue
		}
		text := strconv.FormatInt(int64(volts), 10)
		out[i].Labels["rated_voltage_min"] = text
		out[i].Labels["rated_voltage_max"] = text
	}
}

// fillPhaseRatedAmps copies a single nameplate current onto phases that have
// no rated_amps. "32A" becomes 32 on every phase of that pdu_id. A range does
// not parse and is left alone. An agent-supplied phase rating is not replaced.
func fillPhaseRatedAmps(out []promutil.Series) {
	amps := map[string]string{}
	for i := range out {
		if out[i].Name != "snmp_pdu_system_info" {
			continue
		}
		n, err := parseJoinNumber(out[i].Labels["rated_amps"])
		if err != nil || n <= 0 {
			continue
		}
		amps[out[i].Labels["pdu_id"]] = formatJoinValue(n)
	}
	if len(amps) == 0 {
		return
	}
	for i := range out {
		if out[i].Name != "snmp_pdu_phase_info" || out[i].Labels["rated_amps"] != "" {
			continue
		}
		v := amps[out[i].Labels["pdu_id"]]
		if v == "" {
			continue
		}
		out[i].Labels["rated_amps"] = v
	}
}

func cloneMappings(in map[string]Mapping) map[string]Mapping {
	out := map[string]Mapping{}
	for k, v := range in {
		out[k] = v
	}
	return out
}

func alsoEmitSeries(in []promutil.Series, targets []string) []promutil.Series {
	if len(targets) == 0 || len(in) == 0 {
		return nil
	}
	var out []promutil.Series
	for _, name := range targets {
		for _, s := range in {
			labels := map[string]string{}
			for k, v := range s.Labels {
				labels[k] = v
			}
			out = append(out, promutil.Series{Name: name, Labels: labels, Value: s.Value})
		}
	}
	return out
}

type rawIndex struct {
	byName map[string][]promutil.Series
}

func indexRaw(raw []promutil.Series) rawIndex {
	idx := rawIndex{byName: map[string][]promutil.Series{}}
	for _, s := range raw {
		idx.byName[s.Name] = append(idx.byName[s.Name], s)
	}
	return idx
}

func (e *Engine) applySource(target string, def MetricDef, src Source, idx rawIndex, enums EnumTables) ([]promutil.Series, error) {
	var out []promutil.Series
	for _, s := range idx.byName[src.Metric] {
		if src.When != nil && !whenMatch(src.When, s, idx) {
			continue
		}
		value := s.Value
		labels := map[string]string{}
		for dst, srcLabel := range src.Labels {
			if isTemplate(srcLabel) {
				if v, ok := renderTemplate(srcLabel, s.Labels); ok {
					labels[dst] = v
				}
				continue
			}
			if v, ok := s.Labels[srcLabel]; ok {
				labels[dst] = v
			} else if srcLabel == src.Metric {
				labels[dst] = fmt.Sprintf("%g", s.Value)
			}
		}
		transforms := src.Transforms
		enumTable := src.Enum
		enumLabel := src.EnumFromLabel
		if enumTable == "" && len(transforms) > 0 {
			for _, t := range transforms {
				if t.Enum != "" {
					enumTable = t.Enum
					enumLabel = t.EnumFromLabel
				}
			}
		}
		var err error
		value, labels, err = applyTransforms(value, labels, s, transforms, idx)
		if err != nil {
			continue
		}
		for label, table := range src.LabelEnums {
			if v, ok := labels[label]; ok && v != "" {
				labels[label] = mapEnumLabel(enums, table, v)
			}
		}
		for label, fb := range src.LabelFallbacks {
			if labels[label] != "" {
				continue
			}
			if v, ok := labelFallback(s, fb, labels, idx, enums); ok {
				labels[label] = v
			}
		}
		if enumTable != "" {
			from := enumLabel
			if from == "" {
				from = strings.TrimSuffix(src.Metric, "_info")
			}
			raw := ""
			if v, ok := s.Labels[from]; ok {
				raw = v
			} else {
				raw = formatJoinValue(s.Value)
			}
			mapped := mapEnumLabel(enums, enumTable, raw)
			outLabel := "health"
			if strings.Contains(target, "_status") {
				outLabel = "status"
			}
			labels[outLabel] = mapped
		}
		if def.Kind == "info" {
			value = 1
		}
		if src.OmitZero && value == 0 {
			continue
		}
		if src.OmitGt != nil && value > *src.OmitGt {
			continue
		}
		if src.OmitLt != nil && value < *src.OmitLt {
			continue
		}
		if src.OmitLte != nil && value <= *src.OmitLte {
			continue
		}
		postProcessJoinLabels(target, labels)
		if math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		out = append(out, promutil.Series{Name: target, Labels: labels, Value: value})
	}
	return out, nil
}

func applyTransforms(value float64, labels map[string]string, src promutil.Series, transforms []Transform, idx rawIndex) (float64, map[string]string, error) {
	for _, t := range transforms {
		if t.Scale != nil {
			value *= *t.Scale
		}
		if t.Offset != nil {
			value += *t.Offset
		}
		if t.ParsePercent {
			if v, ok := src.Labels[src.Name]; ok {
				parsed, err := promutil.ParseFloatLabel(v)
				if err != nil {
					return 0, labels, err
				}
				value = parsed / 100.0
			}
		}
		if t.ParseFloat {
			if v, ok := src.Labels[src.Name]; ok {
				parsed, err := promutil.ParseFloatLabel(v)
				if err != nil {
					return 0, labels, err
				}
				value = parsed
			}
		}
		if t.ParseFloatLabel != "" {
			if v, ok := src.Labels[t.ParseFloatLabel]; ok {
				parsed, err := promutil.ParseFloatLabel(v)
				if err != nil {
					return 0, labels, err
				}
				value = parsed
			}
		}
		if t.DecimalDigitsMetric != "" {
			digits, found, valid := decimalDigits(src, idx.byName[t.DecimalDigitsMetric], t.JoinOn)
			if found && !valid {
				return 0, labels, fmt.Errorf("invalid decimal digits value for %s", t.DecimalDigitsMetric)
			}
			if !found {
				if t.DecimalDigitsDefault == nil {
					return 0, labels, fmt.Errorf("missing decimal digits metric %s", t.DecimalDigitsMetric)
				}
				digits = *t.DecimalDigitsDefault
			}
			value /= math.Pow10(digits)
		}
		if t.TemperatureUnitMetric != "" {
			unit, ok := sharedIndexPeer(src, idx.byName[t.TemperatureUnitMetric])
			if !ok {
				return 0, labels, fmt.Errorf("missing temperature unit metric %s", t.TemperatureUnitMetric)
			}
			if whenValueEquals(unit.Value, t.FahrenheitValue) {
				value = (value - 32) * 5 / 9
			}
		}
		if t.MultiplyMetric != "" {
			peer, ok := findPeer(src, idx.byName[t.MultiplyMetric], t.JoinOn)
			if !ok {
				return 0, labels, fmt.Errorf("missing peer metric %s", t.MultiplyMetric)
			}
			value *= peer.Value
		}
		if t.DivideMetric != "" {
			peer, ok := findPeer(src, idx.byName[t.DivideMetric], t.JoinOn)
			if !ok || peer.Value == 0 {
				return 0, labels, fmt.Errorf("missing peer metric %s", t.DivideMetric)
			}
			value /= peer.Value
		}
		for k, v := range t.ConstantLabel {
			labels[k] = v
		}
		for _, k := range t.DropSourceLabels {
			delete(labels, k)
		}
	}
	return value, labels, nil
}

func findPeer(src promutil.Series, peers []promutil.Series, joinOn []string) (promutil.Series, bool) {
	for _, p := range peers {
		match := true
		for _, k := range joinOn {
			if src.Labels[k] != p.Labels[k] {
				match = false
				break
			}
		}
		if match {
			return p, true
		}
	}
	return promutil.Series{}, false
}

// decimalDigits finds the digits row for src: by joinOn labels when given,
// otherwise by every index label the two series share. Values outside 0..9
// are treated as missing rather than trusted.
// decimalDigits returns the digits from the peer row matching src. found is
// false when no row matches; valid is false when the row is not an integer 0–9.
func decimalDigits(src promutil.Series, peers []promutil.Series, joinOn []string) (digits int, found, valid bool) {
	for _, p := range peers {
		if len(joinOn) > 0 {
			if _, ok := findPeer(src, []promutil.Series{p}, joinOn); !ok {
				continue
			}
		} else if !seriesSharesIndex(src, p) {
			continue
		}
		d := int(p.Value)
		if float64(d) != p.Value || d < 0 || d > 9 {
			return 0, true, false
		}
		return d, true, true
	}
	return 0, false, false
}

var templateField = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)(?::0(\d))?\}`)

func labelFallback(src promutil.Series, fb LabelFallback, labels map[string]string, idx rawIndex, enums EnumTables) (string, bool) {
	value := ""
	found := false
	for _, peer := range idx.byName[fb.Metric] {
		if !seriesSharesIndex(src, peer) {
			continue
		}
		if fb.Label != "" {
			value = peer.Labels[fb.Label]
		} else {
			value = formatJoinValue(peer.Value)
		}
		found = value != ""
		break
	}
	if !found {
		return "", false
	}
	if fb.Enum != "" {
		value = mapEnumLabel(enums, fb.Enum, value)
	}
	tmpl := fb.Template
	if tmpl == "" {
		tmpl = "{value}"
	}
	return templateField.ReplaceAllStringFunc(tmpl, func(m string) string {
		parts := templateField.FindStringSubmatch(m)
		v := value
		if parts[1] != "value" {
			v = labels[parts[1]]
		}
		if parts[2] != "" {
			if n, err := strconv.Atoi(v); err == nil {
				width, _ := strconv.Atoi(parts[2])
				v = fmt.Sprintf("%0*d", width, n)
			}
		}
		return v
	}), true
}

func sharedIndexPeer(src promutil.Series, peers []promutil.Series) (promutil.Series, bool) {
	for _, p := range peers {
		if seriesSharesIndex(src, p) {
			return p, true
		}
	}
	return promutil.Series{}, false
}

func seriesSharesIndex(a, b promutil.Series) bool {
	for k, av := range a.Labels {
		if bv, ok := b.Labels[k]; ok && av != bv {
			return false
		}
	}
	return true
}

func whenMatch(w *When, s promutil.Series, idx rawIndex) bool {
	if w.Metric != "" {
		for _, peer := range idx.byName[w.Metric] {
			if !seriesSharesIndex(s, peer) {
				continue
			}
			if w.Equals != "" && !whenValueEquals(peer.Value, w.Equals) {
				continue
			}
			if w.NotEquals != "" && whenValueEquals(peer.Value, w.NotEquals) {
				continue
			}
			return true
		}
		return false
	}
	label := w.Label
	if label == "" {
		return true
	}
	v := s.Labels[label]
	if w.Equals != "" {
		return v == w.Equals
	}
	if w.Contains != "" {
		return strings.Contains(v, w.Contains)
	}
	if w.NotEquals != "" && v == w.NotEquals {
		return false
	}
	return true
}

func lookupEnum(enums EnumTables, table, key string) (string, bool) {
	if enums == nil {
		return "", false
	}
	t, ok := enums[table]
	if !ok {
		return "", false
	}
	v, ok := t[key]
	return v, ok
}

func mapHealthLabel(enums EnumTables, raw string) string {
	return mapEnumLabel(enums, "health", raw)
}

func mapEnumLabel(enums EnumTables, table, raw string) string {
	if raw == "" {
		if table == "health" {
			return "Unknown"
		}
		return raw
	}
	if mapped, ok := lookupEnum(enums, table, raw); ok {
		return mapped
	}
	if mapped, ok := lookupEnum(enums, table, strings.ToLower(raw)); ok {
		return mapped
	}
	return raw
}

func (e *Engine) applyJoinInfo(target string, def MetricDef, ji *JoinInfo, idx rawIndex, enums EnumTables) ([]promutil.Series, error) {
	if !ji.Singleton && len(ji.Indexes) == 0 {
		return nil, fmt.Errorf("%s: join_info requires indexes or singleton", target)
	}
	groups := map[string]map[string]string{}
	for field, metric := range ji.Fields {
		for _, s := range idx.byName[metric] {
			key := joinKey(s, ji)
			if key == "" {
				continue
			}
			if groups[key] == nil {
				groups[key] = map[string]string{}
			}
			if v, ok := extractJoinFieldValue(s, field, metric); ok {
				if joinValueIgnored(v, ji.IgnoreValues[field]) {
					continue
				}
				if scale, ok := ji.Scales[field]; ok {
					if parsed, err := parseJoinNumber(v); err == nil {
						v = formatJoinValue(parsed * scale)
					}
				}
				if existing, ok := groups[key][field]; !ok || existing == "" {
					groups[key][field] = v
				}
			}
		}
	}
	var out []promutil.Series
	for key, labels := range groups {
		if len(labels) == 0 {
			continue
		}
		fillIndexFieldsFromKey(labels, key, ji)
		enrichJoinByLabel(labels, ji.EnrichByLabel, idx)
		enrichJoinSingleton(labels, ji.EnrichSingleton, idx)
		applyExtract(labels, ji.Extract)
		applyDecodeOctets(labels, ji.DecodeOctets)
		if len(ji.LabelTemplates) > 0 {
			indexValues := parseIndexKey(key)
			for field, tmpl := range ji.LabelTemplates {
				if v, ok := renderTemplate(tmpl, labels, indexValues); ok {
					labels[field] = v
				}
			}
		}
		for field, table := range ji.FieldEnums {
			if v, ok := labels[field]; ok && v != "" {
				labels[field] = mapEnumLabel(enums, table, v)
			}
		}
		if joinOmitGroup(labels, ji.OmitIfZero) {
			continue
		}
		if joinOmitLabelContains(labels, ji.OmitIfLabelContains) {
			continue
		}
		if joinSkipLabelEquals(labels, ji.KeepIfLabelEquals) {
			continue
		}
		if joinSkipLabelContains(labels, ji.KeepIfLabelContains) {
			continue
		}
		if joinSkipLabelIn(labels, ji.KeepIfLabelIn) {
			continue
		}
		for k, v := range ji.ConstantLabels {
			if _, ok := labels[k]; !ok {
				labels[k] = v
			}
		}
		if h, ok := labels["health"]; ok && strings.HasSuffix(target, "_health_info") {
			labels["health"] = mapHealthLabel(enums, h)
		}
		if s, ok := labels["state"]; ok && strings.HasSuffix(target, "_state_info") {
			labels["state"] = mapEnumLabel(enums, "component_state", s)
		}
		postProcessJoinLabels(target, labels)
		for _, k := range ji.DropLabels {
			delete(labels, k)
		}
		value := 1.0
		if ji.ValueField != "" {
			raw, ok := labels[ji.ValueField]
			delete(labels, ji.ValueField)
			if !ok || raw == "" {
				continue
			}
			parsed, err := strconv.ParseFloat(raw, 64)
			if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
				continue
			}
			value = parsed
		}
		out = append(out, promutil.Series{Name: target, Labels: labels, Value: value})
	}
	return out, nil
}

// fillIndexFieldsFromKey copies join index values into fields whose source metric
// is that index name. Needed when the index exists only as a label (no OID series).
func fillIndexFieldsFromKey(labels map[string]string, key string, ji *JoinInfo) {
	if ji.Singleton || key == "" || key == "_singleton_" {
		return
	}
	indexValues := parseIndexKey(key)
	for field, metric := range ji.Fields {
		if labels[field] != "" {
			continue
		}
		if v, ok := indexValues[metric]; ok && v != "" {
			labels[field] = v
		}
	}
}

func parseIndexKey(key string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(key, "|") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		out[k] = v
	}
	return out
}

func enrichJoinByLabel(labels map[string]string, rules []EnrichByLabel, idx rawIndex) {
	for _, rule := range rules {
		if rule.On == "" || rule.MatchMetric == "" || len(rule.Indexes) == 0 {
			continue
		}
		if !rule.MatchValue && rule.MatchLabel == "" {
			continue
		}
		local := labels[rule.On]
		if local == "" {
			continue
		}
		if rule.LocalReplace != nil && rule.LocalReplace.Old != "" {
			local = strings.Replace(local, rule.LocalReplace.Old, rule.LocalReplace.New, 1)
		}
		var remoteKey string
		for _, s := range idx.byName[rule.MatchMetric] {
			if rule.MatchValue {
				v, ok := extractJoinFieldValue(s, rule.On, rule.MatchMetric)
				if !ok || v != local {
					continue
				}
			} else if s.Labels[rule.MatchLabel] != local {
				continue
			}
			remoteKey = indexKey(s, rule.Indexes)
			if remoteKey != "" {
				break
			}
		}
		if remoteKey == "" {
			continue
		}
		indexValues := parseIndexKey(remoteKey)
		for field, metric := range rule.Fields {
			if labels[field] != "" {
				continue
			}
			if v, ok := indexValues[metric]; ok && v != "" {
				labels[field] = v
				continue
			}
			for _, s := range idx.byName[metric] {
				if indexKey(s, rule.Indexes) != remoteKey {
					continue
				}
				if v, ok := extractJoinFieldValue(s, field, metric); ok && v != "" {
					labels[field] = v
					break
				}
			}
		}
	}
}

func enrichJoinSingleton(labels map[string]string, rules []EnrichSingleton, idx rawIndex) {
	for _, rule := range rules {
		if len(rule.Indexes) == 0 || len(rule.Fields) == 0 {
			continue
		}
		groups := map[string]map[string]string{}
		for field, metric := range rule.Fields {
			for _, s := range idx.byName[metric] {
				key := indexKey(s, rule.Indexes)
				if key == "" {
					continue
				}
				if groups[key] == nil {
					groups[key] = map[string]string{}
				}
				if v, ok := extractJoinFieldValue(s, field, metric); ok {
					if existing, ok := groups[key][field]; !ok || existing == "" {
						groups[key][field] = v
					}
				}
			}
		}
		for key, g := range groups {
			for field, want := range rule.KeepIfFieldEquals {
				if g[field] != want {
					delete(groups, key)
					break
				}
			}
		}
		if len(groups) != 1 {
			continue
		}
		for key, g := range groups {
			fillIndexFieldsFromKey(g, key, &JoinInfo{Indexes: rule.Indexes, Fields: rule.Fields})
			for field, v := range g {
				if labels[field] == "" && v != "" {
					labels[field] = v
				}
			}
		}
	}
}

func joinValueIgnored(v string, ignored []string) bool {
	for _, skip := range ignored {
		if v == skip {
			return true
		}
	}
	return false
}

// raritanBreakerID reads the overCurrentProtectorIndex off an outletPowerSource
// RowPointer. The pointer is the OID of overCurrentProtectorLabel, indexed by
// pduId and overCurrentProtectorIndex. An inlet or transfer-switch pointer is
// not a breaker.
func raritanBreakerID(pointer string) (string, bool) {
	const prefix = "1.3.6.1.4.1.13742.6.3.4.3.1.2."
	pointer = strings.TrimPrefix(strings.TrimSpace(pointer), ".")
	rest, ok := strings.CutPrefix(pointer, prefix)
	if !ok || rest == "" {
		return "", false
	}
	parts := strings.Split(rest, ".")
	if len(parts) < 2 || parts[len(parts)-1] == "" {
		return "", false
	}
	return parts[len(parts)-1], true
}

func joinOmitGroup(labels map[string]string, fields []string) bool {
	for _, field := range fields {
		v := labels[field]
		if v == "" || v == "0" {
			return true
		}
	}
	return false
}

func joinOmitLabelContains(labels map[string]string, rules map[string]string) bool {
	for field, substr := range rules {
		if substr == "" {
			continue
		}
		if strings.Contains(labels[field], substr) {
			return true
		}
	}
	return false
}

func joinSkipLabelEquals(labels map[string]string, rules map[string]string) bool {
	for field, want := range rules {
		if labels[field] != want {
			return true
		}
	}
	return false
}

func joinSkipLabelContains(labels map[string]string, rules map[string]string) bool {
	for field, substr := range rules {
		if substr == "" {
			continue
		}
		if !strings.Contains(labels[field], substr) {
			return true
		}
	}
	return false
}

func joinSkipLabelIn(labels map[string]string, rules map[string][]string) bool {
	for field, allowed := range rules {
		if len(allowed) == 0 {
			continue
		}
		v := labels[field]
		ok := false
		for _, a := range allowed {
			if v == a {
				ok = true
				break
			}
		}
		if !ok {
			return true
		}
	}
	return false
}

func postProcessJoinLabels(target string, labels map[string]string) {
	if strings.HasPrefix(target, "snmp_server_powersupply_") {
		if labels["name"] == "" && labels["id"] != "" {
			labels["name"] = fmt.Sprintf("PSU%s", labels["id"])
		}
	}
	if target == "snmp_server_bios_info" {
		delete(labels, "type")
	}
	if target == "snmp_switch_chassis_info" {
		delete(labels, "class")
	}
	if target == "snmp_pdu_system_info" {
		delete(labels, "board_type")
		delete(labels, "board_index")
		if raw := labels["rated_amps"]; raw != "" {
			n, err := parseJoinNumber(raw)
			if err != nil || n <= 0 {
				delete(labels, "rated_amps")
			} else {
				labels["rated_amps"] = formatJoinValue(n)
			}
		}
		fillSystemRatingBounds(labels)
	}
	if target == "snmp_pdu_breaker_state_info" {
		delete(labels, "sensor_type")
	}
	if target == "snmp_pdu_outlet_info" {
		if id, ok := raritanBreakerID(labels["breaker_id"]); ok {
			labels["breaker_id"] = id
		} else if strings.Contains(labels["breaker_id"], ".") {
			delete(labels, "breaker_id")
		}
	}
	if target == "snmp_switch_system_info" {
		blob := labels["sys_descr"]
		if m := os10VersionRe.FindStringSubmatch(blob); m != nil {
			labels["firmware_version"] = m[1]
		}
		if labels["model"] == "" {
			if m := os10SystemTypeRe.FindStringSubmatch(blob); m != nil {
				labels["model"] = m[1]
			}
		}
		delete(labels, "sys_descr")
	}
	if target == "snmp_switch_ethernet_info" {
		if d := labels["entity_descr"]; d != "" {
			if m := capacityRe.FindStringSubmatch(d); m != nil {
				labels["capacity"] = m[1]
			}
			delete(labels, "entity_descr")
		}
		delete(labels, "contained_in")
		delete(labels, "module_descr")
		delete(labels, "type")
	}
	if target == "snmp_switch_transceiver_info" {
		if d := labels["entity_descr"]; d != "" {
			if m := capacityRe.FindStringSubmatch(d); m != nil {
				labels["capacity"] = m[1]
			}
			delete(labels, "entity_descr")
		}
		if ifName := labels["if_name"]; ifName != "" {
			labels["name"] = ifName
			delete(labels, "if_name")
		}
		delete(labels, "class")
		for _, k := range []string{"model", "serial_number", "hw_rev"} {
			if labels[k] == "" || labels[k] == "1" {
				delete(labels, k)
			}
		}
	}
	if target == "snmp_switch_portchannel_info" || target == "snmp_switch_vlan_info" {
		delete(labels, "type")
	}
	if target == "snmp_switch_memory_info" || target == "snmp_switch_storage_info" {
		finalizeStorageSizeBytes(labels, "size_units", "allocation_units")
	}
	if target == "snmp_switch_disk_info" {
		if kb := labels["size_kb"]; kb != "" {
			if parsed, err := strconv.ParseFloat(kb, 64); err == nil {
				labels["size_bytes"] = formatJoinValue(parsed * 1024)
			}
			delete(labels, "size_kb")
		}
	}
	if target == "snmp_server_network_adapter_info" {
		if mac, ok := labels["mac_address"]; !ok || !isReadableMAC(mac) {
			if model := labels["model"]; model != "" {
				if idx := strings.LastIndex(model, " - "); idx >= 0 {
					candidate := strings.TrimSpace(model[idx+3:])
					if isReadableMAC(candidate) {
						labels["mac_address"] = candidate
					}
				}
			}
		}
	}
	if strings.Contains(target, "pcie_device") {
		for _, k := range []string{"name", "model", "manufacturer", "fqdd", "description"} {
			if v, ok := labels[k]; ok {
				if decoded := decodeHexDisplayString(v); decoded != v {
					labels[k] = decoded
				}
			}
		}
	}
	if mac, ok := labels["mac_address"]; ok {
		if formatted := formatBinaryMAC(mac); formatted != "" {
			labels["mac_address"] = formatted
		} else if strings.HasPrefix(strings.ToLower(mac), "0x") {
			labels["mac_address"] = formatHexMAC(mac)
		} else if !isReadableMAC(mac) {
			// Drop DisplayString-mangled OctetString (e.g. UTF-8 replacement garbage).
			delete(labels, "mac_address")
		}
	}
}

var capacityRe = regexp.MustCompile(`(?i)Capacity:(\S+)`)
var os10VersionRe = regexp.MustCompile(`(?i)OS Version:\s*(\d+(?:\.\d+)*)`)
var os10SystemTypeRe = regexp.MustCompile(`(?i)System Type:\s*([^\s.\\]+)`)

// decodeHexDisplayString turns snmp_exporter DisplayString hex (0x4144…) into ASCII.
func decodeHexDisplayString(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 4 || !strings.HasPrefix(strings.ToLower(s), "0x") {
		return s
	}
	hexStr := s[2:]
	if len(hexStr)%2 != 0 {
		return s
	}
	b, err := hex.DecodeString(hexStr)
	if err != nil || len(b) == 0 || !utf8.Valid(b) {
		return s
	}
	for _, r := range string(b) {
		if r < 32 || r > 126 {
			return s
		}
	}
	return string(b)
}

func finalizeStorageSizeBytes(labels map[string]string, sizeField, allocField string) {
	sizeRaw, allocRaw := labels[sizeField], labels[allocField]
	delete(labels, sizeField)
	delete(labels, allocField)
	if sizeRaw == "" || allocRaw == "" {
		return
	}
	size, err1 := strconv.ParseFloat(sizeRaw, 64)
	alloc, err2 := strconv.ParseFloat(allocRaw, 64)
	if err1 != nil || err2 != nil {
		return
	}
	labels["size_bytes"] = formatJoinValue(size * alloc)
}

func isReadableMAC(s string) bool {
	if s == "" {
		return false
	}
	if macRegexp.MatchString(s) {
		return true
	}
	for _, r := range s {
		if r < 32 || r > 126 {
			return false
		}
	}
	return strings.HasPrefix(strings.ToLower(s), "0x") && len(strings.TrimPrefix(strings.ToLower(s), "0x")) == 12
}

var macRegexp = regexp.MustCompile(`(?i)^([0-9a-f]{2}:){5}[0-9a-f]{2}$`)

func formatHexMAC(s string) string {
	s = strings.TrimPrefix(strings.ToLower(s), "0x")
	if len(s) != 12 {
		return s
	}
	var parts []string
	for i := 0; i < 12; i += 2 {
		parts = append(parts, strings.ToUpper(s[i:i+2]))
	}
	return strings.Join(parts, ":")
}

func formatBinaryMAC(s string) string {
	if macRegexp.MatchString(s) {
		parts := strings.Split(s, ":")
		for i := range parts {
			parts[i] = strings.ToUpper(parts[i])
		}
		return strings.Join(parts, ":")
	}
	// Raw 6-byte OctetString (common when snmp_exporter emits PhysAddress as DisplayString).
	b := []byte(s)
	if len(b) == 6 {
		parts := make([]string, 6)
		for i := 0; i < 6; i++ {
			parts[i] = fmt.Sprintf("%02X", b[i])
		}
		return strings.Join(parts, ":")
	}
	return ""
}

func joinKey(s promutil.Series, ji *JoinInfo) string {
	if ji.Singleton {
		return "_singleton_"
	}
	return indexKey(s, ji.Indexes)
}

func extractJoinFieldValue(s promutil.Series, field, metric string) (string, bool) {
	if v, ok := s.Labels[metric]; ok && v != "" {
		return v, true
	}
	if strings.HasSuffix(metric, "_info") {
		base := strings.TrimSuffix(metric, "_info")
		if v, ok := s.Labels[base]; ok && v != "" {
			return v, true
		}
	}
	if s.Name == metric {
		if s.Value == 0 || s.Value == 1 {
			if _, ok := s.Labels[metric]; ok {
				return "", false
			}
		}
		return formatJoinValue(s.Value), true
	}
	if v, ok := s.Labels[field]; ok && v != "" {
		return v, true
	}
	if field == "health" {
		if v, ok := s.Labels[strings.TrimSuffix(metric, "_info")]; ok && v != "" {
			return v, true
		}
	}
	if field == "id" {
		if v, ok := s.Labels[metric]; ok && v != "" {
			return v, true
		}
		for _, k := range []string{metric + "Index", metric + "Number"} {
			if v, ok := s.Labels[k]; ok && v != "" {
				return v, true
			}
		}
	}
	return "", false
}

func whenValueEquals(v float64, want string) bool {
	return fmt.Sprintf("%g", v) == want || strconv.Itoa(int(v)) == want
}

// parseJoinNumber accepts a plain number or a number with a trailing ampere unit ("16A").
func parseJoinNumber(s string) (float64, error) {
	if n, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
		return n, nil
	}
	s = strings.TrimSpace(s)
	if len(s) > 1 && (s[len(s)-1] == 'A' || s[len(s)-1] == 'a') {
		return strconv.ParseFloat(strings.TrimSpace(s[:len(s)-1]), 64)
	}
	return 0, fmt.Errorf("not a number")
}

func formatJoinValue(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Sprintf("%g", v)
	}
	if v == math.Trunc(v) && v >= -9223372036854775808 && v <= 9223372036854775807 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func indexKey(s promutil.Series, indexes []string) string {
	parts := make([]string, 0, len(indexes))
	for _, k := range indexes {
		v, ok := s.Labels[k]
		if !ok {
			return ""
		}
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, "|")
}

func overlayMatches(o ModelOverlay, id Identity) bool {
	if len(o.Match.Any) == 0 {
		return false
	}
	for _, rule := range o.Match.Any {
		if rule.ProductNameRegex != "" && id.ProductName != "" {
			re, err := regexp.Compile(rule.ProductNameRegex)
			if err == nil && re.MatchString(id.ProductName) {
				return true
			}
		}
		if rule.MachineType != "" && id.MachineType == rule.MachineType {
			return true
		}
	}
	return false
}

func labelsKey(labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(labels[k])
		b.WriteByte(';')
	}
	return b.String()
}
