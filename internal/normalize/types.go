// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Asama Inc.

package normalize

type MetricDef struct {
	Kind   string   `yaml:"kind"`
	Unit   string   `yaml:"unit"`
	Labels []string `yaml:"labels"`
	Help   string   `yaml:"help"`
}

type Transform struct {
	Scale           *float64 `yaml:"scale"`
	Offset          *float64 `yaml:"offset"`
	ParsePercent    bool     `yaml:"parse_percent"`
	ParseFloat      bool     `yaml:"parse_float"`
	ParseFloatLabel string   `yaml:"parse_float_label"`
	MultiplyMetric  string   `yaml:"multiply_metric"`
	// DecimalDigitsMetric scales the value by 10^-digits, where digits is the
	// value of this metric on the row with the same index (join_on narrows the
	// match). DecimalDigitsDefault applies when the scrape has no such row;
	// without it the series is dropped.
	DecimalDigitsMetric  string `yaml:"decimal_digits_metric"`
	DecimalDigitsDefault *int   `yaml:"decimal_digits_default"`
	// TemperatureUnitMetric names the device's unit setting: a scalar, or a
	// column on the same index. When its value equals FahrenheitValue the
	// value (already scaled) is converted to Celsius; any other value leaves it
	// as Celsius. No unit row drops the series: the unit is unknown.
	TemperatureUnitMetric string            `yaml:"temperature_unit_metric"`
	FahrenheitValue       string            `yaml:"fahrenheit_value"`
	DivideMetric          string            `yaml:"divide_metric"`
	JoinOn                []string          `yaml:"join_on"`
	Enum                  string            `yaml:"enum"`
	EnumFromLabel         string            `yaml:"enum_from_label"`
	ConstantLabel         map[string]string `yaml:"constant_label"`
	DropSourceLabels      []string          `yaml:"drop_source_labels"`
}

type When struct {
	Label     string `yaml:"label"`
	Equals    string `yaml:"equals"`
	NotEquals string `yaml:"not_equals"`
	Contains  string `yaml:"contains"`
	Metric    string `yaml:"metric"`
}

type Source struct {
	Metric     string      `yaml:"metric"`
	Transforms []Transform `yaml:"transforms"`
	// Labels maps an output label to a source label. A value with braces is a
	// template over the source labels, e.g. "{jnxOperatingL1Index}.{jnxOperatingL2Index}";
	// the label is left out when a placeholder has no value.
	Labels     map[string]string `yaml:"labels"`
	LabelEnums map[string]string `yaml:"label_enums"` // label → enum table (after Labels filled)
	// LabelFallbacks fill an output label that is still empty after Labels.
	LabelFallbacks map[string]LabelFallback `yaml:"label_fallbacks"`
	When           *When                    `yaml:"when"`
	Enum           string                   `yaml:"enum"`
	EnumFromLabel  string                   `yaml:"enum_from_label"`
	OmitZero       bool                     `yaml:"omit_zero"`
	OmitGt         *float64                 `yaml:"omit_gt"`  // drop if value > threshold (after transforms)
	OmitLt         *float64                 `yaml:"omit_lt"`  // drop if value < threshold (after transforms)
	OmitLte        *float64                 `yaml:"omit_lte"` // drop if value <= threshold (after transforms)
}

// LabelFallback builds a label from a peer series on the same index: the
// peer's Label value (or its value when Label is empty), mapped through Enum
// when set, then rendered with Template. Template placeholders are {value}
// and any output label, e.g. {id}; {id:02} zero-pads a numeric label.
// The default template is "{value}".
type LabelFallback struct {
	Metric   string `yaml:"metric"`
	Label    string `yaml:"label"`
	Enum     string `yaml:"enum"`
	Template string `yaml:"template"`
}

// EnrichByLabel copies fields from another SNMP table by matching a local label
// to a remote series label or value (e.g. PSU PPID ↔ serial, or LACP oper key ↔ admin key).
type EnrichByLabel struct {
	On           string            `yaml:"on"`
	MatchMetric  string            `yaml:"match_metric"`
	MatchLabel   string            `yaml:"match_label"`
	MatchValue   bool              `yaml:"match_value"` // match On to series value instead of MatchLabel
	LocalReplace *ReplaceRule      `yaml:"local_replace"`
	Indexes      []string          `yaml:"indexes"`
	Fields       map[string]string `yaml:"fields"`
}

type ReplaceRule struct {
	Old string `yaml:"old"`
	New string `yaml:"new"`
}

// EnrichSingleton copies fields from another table when that table has exactly one index group
// (e.g. single chassis OS10 row → ENTITY chassis labels).
type EnrichSingleton struct {
	Indexes []string          `yaml:"indexes"`
	Fields  map[string]string `yaml:"fields"`
	// KeepIfFieldEquals keeps only the index groups whose fields have these
	// values before the single-group check (e.g. the ENTITY chassis row, class 3).
	KeepIfFieldEquals map[string]string `yaml:"keep_if_field_equals"`
}

// Extract sets Label from the first capture group of Regex applied to the
// From label, when Label is still empty (e.g. firmware version from sysDescr).
type Extract struct {
	Label string `yaml:"label"`
	From  string `yaml:"from"`
	Regex string `yaml:"regex"`
}

// DecodeOctets rewrites Label when snmp_exporter printed it as hex ("0x4C…")
// because it has no display format for the value. TypeFrom names the label
// holding the LLDP subtype (macAddress, networkAddress, interfaceName, ...):
// a MAC becomes AA:BB:CC:DD:EE:FF, a network address becomes an IPv4/IPv6
// address, and any other type becomes text when the bytes are printable.
// A value that is not hex, or whose type is unknown, is left as it is.
type DecodeOctets struct {
	Label    string `yaml:"label"`
	TypeFrom string `yaml:"type_from"`
}

type JoinInfo struct {
	Singleton           bool                `yaml:"singleton"`
	Indexes             []string            `yaml:"indexes"`
	Fields              map[string]string   `yaml:"fields"`
	Scales              map[string]float64  `yaml:"scales"`
	IgnoreValues        map[string][]string `yaml:"ignore_values"` // drop these raw field values when collapsing a join
	ConstantLabels      map[string]string   `yaml:"constant_labels"`
	OmitIfZero          []string            `yaml:"omit_if_zero"`
	OmitIfLabelContains map[string]string   `yaml:"omit_if_label_contains"`
	KeepIfLabelEquals   map[string]string   `yaml:"keep_if_label_equals"`
	KeepIfLabelContains map[string]string   `yaml:"keep_if_label_contains"`
	KeepIfLabelIn       map[string][]string `yaml:"keep_if_label_in"`
	EnrichByLabel       []EnrichByLabel     `yaml:"enrich_by_label"`
	EnrichSingleton     []EnrichSingleton   `yaml:"enrich_singleton"`
	FieldEnums          map[string]string   `yaml:"field_enums"` // label → enum table name
	ValueField          string              `yaml:"value_field"` // use this label as series value (gauge/counter)
	Extract             []Extract           `yaml:"extract"`
	DecodeOctets        []DecodeOctets      `yaml:"decode_octets"`
	// LabelTemplates build a label from other labels and the join index values,
	// e.g. id: "{jnxContentsL1Index}.{jnxContentsL2Index}". Applied after enrichment.
	LabelTemplates map[string]string `yaml:"label_templates"`
	// DropLabels removes helper fields (used only for filtering or extraction) from the output.
	DropLabels []string `yaml:"drop_labels"`
}

type Mapping struct {
	Sources  []Source  `yaml:"sources"`
	JoinInfo *JoinInfo `yaml:"join_info"`
	AlsoEmit []string  `yaml:"also_emit"` // duplicate join/source series under these metric names
}

type ModulePack struct {
	Vendor string `yaml:"vendor"`
	Module string `yaml:"module"`
	// Include lists shared mapping files, relative to the class directory
	// (e.g. common/standard_telemetry.yaml). Mappings in this file replace an
	// included mapping of the same metric.
	Include  []string           `yaml:"include"`
	Mappings map[string]Mapping `yaml:"mappings"`
}

type ProfileIdentity struct {
	ProductNameOID  string `yaml:"product_name_oid"`
	MachineTypeOID  string `yaml:"machine_type_oid"`
	SerialNumberOID string `yaml:"serial_number_oid"`
}

type Profile struct {
	Vendor       string   `yaml:"vendor"`
	DisplayName  string   `yaml:"display_name"`
	Auths        []string `yaml:"auths"`
	SysObjectIDs []string `yaml:"sysObjectID"`
	// RequiresOID, when set, must answer for the pack to be chosen: a GETNEXT
	// on it has to return a value inside that subtree. It separates packs that
	// share a sysObjectID (Liebert PDUs and UPSes) and gates fallbacks.
	RequiresOID string `yaml:"requires_oid"`
	// Fallback > 0 makes the pack a candidate for devices whose sysObjectID no
	// pack claims. Fallbacks are tried in ascending order and need RequiresOID.
	Fallback int               `yaml:"fallback"`
	Identity ProfileIdentity   `yaml:"identity"`
	Modules  map[string]string `yaml:"modules"`
}

type MatchRule struct {
	ProductNameRegex string `yaml:"product_name_regex"`
	MachineType      string `yaml:"machine_type"`
}

type Match struct {
	Any []MatchRule `yaml:"any"`
}

type ModelOverlay struct {
	Match     Match              `yaml:"match"`
	Overrides map[string]Mapping `yaml:"overrides"`
}

type EnumTables map[string]map[string]string

type Catalog struct {
	Metrics     map[string]MetricDef
	Enums       EnumTables
	Vendors     map[string]*VendorPack
	Models      map[string][]ModelOverlay // vendor or class/_global -> overlays
	MetricClass map[string]string         // canonical metric -> device class
	VendorClass map[string]string         // vendor id -> device class
}

type VendorPack struct {
	ID        string
	Class     string // server | switch | pdu
	Profile   Profile
	Enums     EnumTables
	Telemetry ModulePack
	Inventory ModulePack
	Models    []ModelOverlay
}
