# SNMP canonical metrics

Clients query **stable, class-scoped schemas** regardless of vendor. Metric names use:

```text
snmp_{server|switch|pdu}_<rest>
```

| Class | Authoritative contract |
|-------|------------------------|
| Server (BMC) | [`deploy/normalize/classes/server/metrics.yaml`](../../deploy/normalize/classes/server/metrics.yaml) |
| Switch | [`deploy/normalize/classes/switch/metrics.yaml`](../../deploy/normalize/classes/switch/metrics.yaml) · [switches/snmp-canonical-metrics.md](../switches/snmp-canonical-metrics.md) |
| PDU | [`deploy/normalize/classes/pdu/metrics.yaml`](../../deploy/normalize/classes/pdu/metrics.yaml) (stub) |

Shared enums: [`deploy/normalize/enums.yaml`](../../deploy/normalize/enums.yaml). Class-specific enums may live under `classes/{class}/enums.yaml`.


## Server (`snmp_server_*`)

Metric names mirror Redfish exporter families with an **`snmp_server_`** prefix (formerly flat `snmp_*`).

| Metric | Kind | Labels | Notes |
|--------|------|--------|-------|
| `snmp_server_chassis_health_info` | info | `health` | Rollup OK / Warning / Critical / Unknown |
| `snmp_server_thermal_sensor_temperature` | gauge | `sensor_name`, `id`, `chassis_id` | °C |
| `snmp_server_thermal_sensor_health_info` | info | + `health` | Per-probe health |
| `snmp_server_thermal_fan_speed_rpm` | gauge | `fan_name`, `id`, `chassis_id` | RPM |
| `snmp_server_thermal_fan_health_info` | info | + `health` | Per-fan health |
| `snmp_server_powersupply_total_consumed_watts` | gauge | `name` | Chassis draw |
| `snmp_server_powersupply_input_volts` | gauge | `name`, `id`, `chassis_id` | Per-PSU input V |
| `snmp_server_power_voltage_output` | gauge | `name`, `id`, `chassis_id` | Volts |
| `snmp_server_thermal_sensor_{upper,lower}_threshold_{noncritical,critical,fatal}` | gauge | as the reading | °C, read from the BMC. Lenovo: all levels. Dell: noncritical and critical. HPE: upper noncritical and critical; blowout(5) is a fan speed-up point and is not published |
| `snmp_server_thermal_fan_lower_threshold_{noncritical,critical}` | gauge | as the reading | RPM. Dell only |
| `snmp_server_power_voltage_{upper,lower}_threshold_{noncritical,critical,fatal}` | gauge | as the reading | Volts. Lenovo only |
| `snmp_server_system_info` | info | `manufacturer`, `model`, `serial_number`, `sku` | Identity |
| `snmp_server_bmc_info` | info | `firmware_version` | BMC FW |
| `snmp_server_processor_info` | info | `id`, `model`, … | CPU inventory |
| `snmp_server_memory_info` | info | `id`, `capacity_mib`, … | DIMM inventory |
| `snmp_server_powersupply_info` | info | `id`, `name`, … | PSU inventory |
| `snmp_server_drive_info` | info | `id`, `model`, … | Drive inventory |
| `snmp_server_powersupply_input_watts` | gauge | `name`, `id`, `chassis_id` | Per-PSU input power (W). Supermicro |
| `snmp_server_power_sensor_watts` | gauge | `name`, `id`, `chassis_id` | Generic power sensor of unknown scope (W). server_generic |
| `snmp_server_power_sensor_amperes` | gauge | `name`, `id`, `chassis_id` | Current sensor (A). Supermicro PSU input, server_generic |

Full list: `classes/server/metrics.yaml`.

Vendor notes: [Supermicro (experimental)](supermicro-bmc-snmp.md) · [generic ENTITY-SENSOR fallback, Gigabyte / MiTAC / ASUS](generic-bmc-snmp.md).

## Switch (`snmp_switch_*`)

Full contract: [switches/snmp-canonical-metrics.md](../switches/snmp-canonical-metrics.md). Live OS10 audit: [switches/dell-os10-snmp-inventory.md](../switches/dell-os10-snmp-inventory.md).

Initial Dell OS10 contract (interfaces + FRU health + identity):

| Metric | Kind | Notes |
|--------|------|-------|
| `snmp_switch_system_info` | info | Identity |
| `snmp_switch_chassis_info` | info | Chassis inventory |
| `snmp_switch_chassis_temp_celsius` | gauge | Chassis temp |
| `snmp_switch_ethernet_info` / `snmp_switch_portchannel_info` / `snmp_switch_vlan_info` | info | IF-MIB inventory split by ifType |
| `snmp_switch_if_oper_status` / `snmp_switch_if_admin_status` | info | up/down/… |
| `snmp_switch_if_{in,out}_{octets,errors,discards}` | counter | IF-MIB counters |
| `snmp_switch_psu_info` / `snmp_switch_psu_health_info` | info | OS10 PSU |
| `snmp_switch_fan_info` / health | info | Fans |
| `snmp_switch_fan_tray_info` / health | info | Fan trays |
| `snmp_switch_card_info` / health / temp | info/gauge | Cards |

Arista pack is a **profile stub** until a live device is available (standard IF-MIB/ENTITY-MIB only; no `os10*`).

## HTTP

```
GET /snmp?target=<ip>&module=telemetry|inventory|pcie&auth=<v2c|v3>
```

- `normalize=false` — raw MIB metric names (debug).
- `vendor=dell|hpe|lenovo|dell_os10|…` — override discovery-based vendor selection.

## Vendor packs

```
deploy/normalize/classes/{server,switch,pdu}/vendors/{id}/
  profile.yaml      # auth → snmp modules, sysObjectID
  telemetry.yaml    # raw → snmp_{class}_*
  inventory.yaml    # join_info → *_info metrics
  enums.yaml        # vendor enum overrides
  models/*.yaml     # sparse match + overrides
```

Cascade (later wins): class `metrics.yaml` → vendor pack → matching model overlay → class `models/`.

## Scrape cadence vs walk width

**Metric homes** (what clients see) are separate from **SNMP walk width** (what the exporter requests).

| Module | Cadence | Metrics | Walks |
|--------|---------|---------|-------|
| **telemetry** | Frequent | Live gauges + all `*_health_info` / `*_state_info` / redundancy / SMART / media life | **Narrow**: status/state/health columns + index/name lookups + sensor OIDs only |
| **inventory** | Slow OK | `*_info`, firmware, capacity, FRU labels | **Wide**: full identity tables for rich dimensions |

Health signals **stay on telemetry** — do not move them to inventory to save scrape time. Instead, edit the telemetry module in `deploy/generators/server_*.yml` to replace full-table walks (storage/NIC/PCIe/VPD) with leaf column OIDs already used for health mappings in `telemetry.yaml`. The inventory module in that same file remains the only place that walks heavy FRU columns.

After changing generator walks: `./deploy/regenerate.sh`, optionally trim checked-in `telemetry.raw.prom` with `deploy/scripts/trim_telemetry_raw.py`, then re-normalize fixtures via `go run ./tools/gen-testdata -all`.

## Example PromQL

```promql
snmp_server_thermal_sensor_temperature{hostname="nxt-dell-test", sensor_name="CPU1 Temp"}
snmp_server_powersupply_total_consumed_watts{hostname="nxt-hpe-test"}
snmp_switch_if_oper_status{hostname="switch-lab-1", status="up"}
snmp_switch_psu_health_info{hostname="switch-lab-1"}
```

## Extending

### New vendor

1. Generator YAML + `./deploy/regenerate.sh`
2. Copy `classes/{class}/vendors/_template/` → `vendors/{id}/`
3. Map raw MIB names in telemetry/inventory YAML (no Go vendor switches)
4. Fixture under `fixtures/testdata/` + test in `internal/normalize/`
5. Run `deploy/scripts/coverage_report.go`
6. Update the vendor inventory doc under `docs/servers/` when adding walks or mappings

### New canonical metric

1. Add to the class `metrics.yaml`
2. Wire sources in each vendor pack that supports it
3. Others remain uncovered (listed in coverage report)

### New model quirk

Add `vendors/{id}/models/{slug}.yaml` with `match` + `overrides` keyed by `snmp_{class}_*` names.

## Transform ops (YAML)

| Op | Example |
|----|---------|
| `scale` | Dell temp ×0.1 |
| `decimal_digits_metric` | Raritan value ÷ 10^digits from the same-index digits row; `decimal_digits_default` when it is missing |
| `temperature_unit_metric` + `fahrenheit_value` | °F → °C when the device's unit setting says Fahrenheit; no unit row drops the series |
| `parse_percent` | Lenovo `fanSpeed` label |
| `parse_float_label` | Lenovo `tempReading` label |
| `multiply_metric` | fan RPM = % × `fanCritLimitLow` |
| `when` | Raritan `sensorType` label; Dell `amperageProbeType` = 26 (`when.metric`) |
| `label_fallbacks` | HPE empty `sensor_name` → `NN-<locale>` from `cpqHeTemperatureLocale` |
| `enum` | MIB token → OK/Warning/Critical or up/down |
| `join_info` | Assemble `*_info` from table columns |

New quirks should compose these ops in YAML; add Go only for missing ops.
