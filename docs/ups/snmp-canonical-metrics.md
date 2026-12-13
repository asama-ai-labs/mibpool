# UPS canonical SNMP metrics

The `ups` class turns vendor UPS MIBs into one set of `snmp_ups_*` metrics.
The model is UPS-MIB (RFC 1628): one UPS per target, with input, output and
bypass lines indexed by `id` (`1`, `2`, `3`). Every value is in base units
(volts, amperes, watts, hertz, percent, seconds, degrees Celsius); packs scale
tenths, minutes and TimeTicks.

Definitions: `deploy/normalize/classes/ups/metrics.yaml`; normalized values:
`deploy/normalize/classes/ups/enums.yaml` plus each vendor's `enums.yaml`.

## Packs and detection

| Pack | MIB | sysObjectID prefixes | requires_oid |
|------|-----|----------------------|--------------|
| `apc_ups` | PowerNet-MIB (`upsBasic*`, `upsAdv*`, `upsHighPrec*`) | APC UPS product branches under `318.1.3` (1, 2, 3, 5, 13, 16, 17, 23, 27, 28, 37, 39) | `1.3.6.1.4.1.318.1.1.1` (PowerNet `ups`) |
| `eaton_ups` | XUPS-MIB | `534.1`, Powerware adapters `534.2.{1,2,3,5,7,8,9,10}`, MGE `705.1` | `1.3.6.1.4.1.534.1.2` (`xupsBattery`) |
| `vertiv_liebert_ups` | LIEBERT-GP-POWER-MIB, -AGENT-MIB, -CONDITIONS-MIB, -ENVIRONMENTAL-MIB | `476.1.42`, `476.1.42.4.2` | `1.3.6.1.4.1.476.1.42.3.5` (`lgpPwr`) |
| `ups_generic` | UPS-MIB (RFC 1628) | none: fallback 10 | `1.3.6.1.2.1.33.1` (`upsObjects`) |

- APC rack PDUs (`318.1.3.4.x`) are not claimed; the `apc_pdu` pack handles them.
- MGE-era Eaton cards (`705.1`) that only fill `xupsEnvironment` and otherwise
  speak UPS-MIB do not answer `xupsBattery` and fall through to `ups_generic`.
- Liebert UPSes and PDUs share sysObjectID `476.1.42`; only UPSes answer `lgpPwr`.
  Liebert cards without `lgpPwr` (APM via lgpFlexible) fall through to `ups_generic`.
- `ups_generic` requires `upsObjects` rather than `upsIdent`, because some agents
  answer the battery / input / output groups without `upsIdent`.

## Metrics

| Metric | Kind | Labels | Meaning |
|--------|------|--------|---------|
| `snmp_ups_system_info` | info | manufacturer, model, serial_number, firmware_version, agent_firmware_version, name, part_number, hw_rev, rated_va, rated_watts, hostname, location | Identity. firmware_version is the UPS, agent_firmware_version the network card. |
| `snmp_ups_battery_status_info` | info | status | Normal, Low, Depleted, Fault, NotPresent, Unknown |
| `snmp_ups_battery_replace_needed` | gauge | | 1 when the batteries need replacing |
| `snmp_ups_battery_charge_percent` | gauge | | Remaining charge |
| `snmp_ups_battery_runtime_seconds` | gauge | | Estimated run time at present load |
| `snmp_ups_battery_voltage_volts` | gauge | | Battery / DC bus voltage |
| `snmp_ups_battery_current_amperes` | gauge | | Battery current (sign is vendor-specific) |
| `snmp_ups_battery_temperature_celsius` | gauge | | Battery or UPS internal temperature |
| `snmp_ups_on_battery_seconds` | gauge | | Time since the switch to battery |
| `snmp_ups_input_voltage_volts` | gauge | id | Input line voltage |
| `snmp_ups_input_current_amperes` | gauge | id | Input line current |
| `snmp_ups_input_power_watts` | gauge | id | Input line active power |
| `snmp_ups_input_frequency_hertz` | gauge | | Input frequency (line 1) |
| `snmp_ups_output_status_info` | info | status | normal, battery, bypass, boost, trim, eco, test, sleeping, off, other, unknown |
| `snmp_ups_output_voltage_volts` | gauge | id | Output line voltage |
| `snmp_ups_output_current_amperes` | gauge | id | Output line current |
| `snmp_ups_output_power_watts` | gauge | id | Output line active power |
| `snmp_ups_output_load_percent` | gauge | id | Output line load |
| `snmp_ups_load_percent` | gauge | | Total UPS load, when the agent reports one figure |
| `snmp_ups_output_frequency_hertz` | gauge | | Output frequency |
| `snmp_ups_bypass_voltage_volts` | gauge | id | Bypass line voltage |
| `snmp_ups_bypass_frequency_hertz` | gauge | | Bypass frequency |
| `snmp_ups_ambient_temperature_celsius` | gauge | | Ambient probe on the UPS card |
| `snmp_ups_alarms_active` | gauge | | Number of active alarms / conditions |
| `snmp_ups_self_test_status_info` | info | status | passed, warning, failed, aborted, in_progress, not_run, unknown |

## Per-vendor mapping

Units in brackets are the raw MIB units the pack converts from.

| Metric | UPS-MIB (`ups_generic`) | APC PowerNet (`apc_ups`) | Eaton XUPS (`eaton_ups`) | Liebert lgpPwr (`vertiv_liebert_ups`) |
|--------|------------------------|--------------------------|--------------------------|---------------------------------------|
| system_info | upsIdent*, upsConfigOutputVA / Power, sysName, sysLocation | upsBasicIdentModel / Name, upsAdvIdentFirmwareRevision / SerialNumber / SkuNumber / HardwareRevision, upsAdvOutputKVACapacity [kVA]; manufacturer is the constant APC | xupsIdent*, xupsConfigOutputWatts | lgpAgentDevice* (row 1), lgpAgentIdentFirmwareVersion, NomVA / NomW of the output-to-load point |
| battery_status_info | upsBatteryStatus | upsBasicBatteryStatus | xupsBatteryAbmStatus (charging / floating / resting / discharging = Normal, checkBattery = Fault) | lgpPwrBatteryCapacityStatus |
| battery_replace_needed | - | upsAdvBatteryReplaceIndicator | xupsBatteryAged | - |
| battery_charge_percent | upsEstimatedChargeRemaining | upsHighPrecBatteryCapacity [0.1 %], else upsAdvBatteryCapacity | xupsBatCapacity | lgpPwrBatteryCapacity |
| battery_runtime_seconds | upsEstimatedMinutesRemaining [min] | upsAdvBatteryRunTimeRemaining [TimeTicks]; 4294967295 dropped | xupsBatTimeRemaining [s] | lgpPwrBatteryTimeRemaining [min]; 65535 dropped |
| battery_voltage_volts | upsBatteryVoltage [0.1 V] | upsHighPrecBatteryActualVoltage [0.1 V], else upsAdvBatteryActualVoltage | xupsBatVoltage | lgpPwrDcMeasurementPointVolts (battery point) |
| battery_current_amperes | upsBatteryCurrent [0.1 A] | upsHighPrecBatteryCurrent [0.1 A], else upsAdvBatteryCurrent | xupsBatCurrent | lgpPwrDcMeasurementPointCurrent (battery point) |
| battery_temperature_celsius | upsBatteryTemperature | upsHighPrecBatteryTemperature [0.1 C], else upsAdvBatteryTemperature (255 dropped) | - | lgpEnvTemperatureMeasurementDegC (battery row) |
| on_battery_seconds | upsSecondsOnBattery | upsBasicBatteryTimeOnBattery [TimeTicks] | - | lgpPwrBatteryPresentDischargeTime |
| input_voltage / current / power | upsInputTable [V, 0.1 A, W] | upsHighPrecInputLineVoltage, else upsAdvInputLineVoltage (id 1) | xupsInputTable | lgpPwrLineMeasurementVolts / Current / TruePower (source 1 input point) |
| input_frequency_hertz | upsInputFrequency line 1 [0.1 Hz] | upsHighPrecInputFrequency, else upsAdvInputFrequency | xupsInputFrequency [0.1 Hz] | lgpPwrMeasurementPointFrequency (input) |
| output_status_info | upsOutputSource | upsBasicOutputStatus | xupsOutputSource | lgpPwrStateUpsOutputSource |
| output_voltage / current / power | upsOutputTable [V, 0.1 A, W] | upsHighPrecOutputVoltage / Current, else upsAdv*; upsAdvOutputActivePower (id 1) | xupsOutputTable | lgpPwrLineMeasurement* (output-to-load point) |
| output_load_percent | upsOutputPercentLoad | upsHighPrecOutputLoad, else upsAdvOutputLoad (id 1) | xupsOutputPercentLoad | lgpPwrLineMeasurementPercentLoad |
| load_percent | - | as output_load_percent | xupsOutputLoad | lgpPwrMeasurementPointVAPercent [0.1 %] |
| output_frequency_hertz | upsOutputFrequency [0.1 Hz] | upsHighPrecOutputFrequency, else upsAdvOutputFrequency | xupsOutputFrequency [0.1 Hz] | lgpPwrMeasurementPointFrequency (output) |
| bypass_voltage / frequency | upsBypassTable, upsBypassFrequency [0.1 Hz] | upsHighPrecInputBypassVoltage / Frequency [0.1] | xupsBypassTable, xupsBypassFrequency | bypass measurement point |
| ambient_temperature_celsius | - | - | xupsEnvAmbientTemp | lgpEnvTemperatureMeasurementDegC (ambient row) |
| alarms_active | upsAlarmsPresent | - | xupsAlarms | lgpConditionsPresent |
| self_test_status_info | upsTestResultsSummary | upsAdvTestDiagnosticsResults | xupsTestBatteryStatus | lgpPwrBatteryTestResult |

### APC high-precision fallback

The engine has no "use B when A is missing" source option, so each APC value
with a high-precision twin is a singleton `join_info`: `value` is the
`upsHighPrec*` scalar (scaled by 0.1), `fallback` the `upsAdv*` scalar, an
`extract` copies `fallback` into `value` only when `value` is empty, and
`value_field: value` turns it into the series value.

### Liebert measurement points

lgpPwr readings are rows keyed by a measurement point whose kind is an OID
(`lgpPwrMeasurementPointId`): `3.5.2.1.1` source 1 input, `3.5.2.1.5` output to
load, `3.5.2.1.7` bypass, `3.5.2.1.6` battery. The generator `lookups` copy that
OID onto every line and DC row, and the pack picks rows with `when`.

## Known gaps

- APC three-phase (`upsPhase*` tables) is not mapped: three-phase APC units report
  line 1 / totals only. APC has no simple active-alarm count.
- UPS-MIB has no serial number and no battery-replace flag (`upsAlarmBatteryBad`
  is an alarm-table row, not a scalar).
- Eaton battery status comes from the ABM charger state; `xupsBatteryFailure`
  and `xupsBatteryLowCapacity` are not folded in.
- MGE-only cards (MG-SNMP-UPS-MIB) are served by UPS-MIB; that MIB is not in the
  MIB set.
