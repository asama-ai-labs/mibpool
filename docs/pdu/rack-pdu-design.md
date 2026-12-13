# Rack PDU support

Design for `snmp_pdu_*` on the rack PDUs captured as walks in [`fixtures/pdu/`](../../fixtures/pdu/) (`snmp.walk` in each model directory). This document is the contract. Do not add metric names, vendor packs, or walks that are not listed here.

Clients keep one schema. Vendor packs only change which OIDs fill it. That is the same split already used for `snmp_server_*` and `snmp_switch_*`.

---

## Fleet in the captures

A poll of 20 PDUs (recorded in `panduit_walk_after.txt`) reported:

| Reported model | Vendor | Count | Agent |
| --- | --- | ---: | --- |
| E42G05L | Panduit | 4 | New MIB, enterprise `19536.16` |
| P36E09M | Panduit | 3 | Legacy G5 MIB, enterprise `19536.10` |
| (none) | Panduit | 1 | Not walked; treat as unknown until `sysObjectID` is read |
| PX3-5730-V2 | Raritan | 8 | PDU2-MIB, enterprise `13742.6` |
| PX3-5730V-V2 | Raritan | 4 | Same MIB family; no separate walk yet |
| MUU3EGZ0-06L137-1C14A9A00-S-SALES | Vertiv Geist | 1 | VERTIV-V5-MIB, `sysObjectID` `21239.42.1.53` (`i03`) |

Walked devices:

| Capture | What answered |
| --- | --- |
| Panduit `.16` system and enterprise walk | `sysDescr` = `Panduit Power Distribution Unit (PDU)`, `sysObjectID` = `1.3.6.1.4.1.19536.16`. Enterprise walk truncated at 400 OIDs, through identity, inlet, 3 phases, and 6 breaker groups. |
| Panduit `.16` outlet walks | Same tree. 42 outlets, per-outlet metering. |
| Panduit `.10` | Model string `346-415V, 32A, 22.0kVA, 50/60Hz`, part `P36E09M`, firmware `3.4.1`. Walk truncated at 400 OIDs inside the group table. |
| Raritan `.13742` | `PX3-5730-V2`, nameplate `380-415V` / `32A` / `21.1-23.0kVA`, firmware `3.3.10.5-43736`, 36 outlets, 6 overcurrent protectors, 1 inlet. Enterprise walk truncated at 600 OIDs, before outlet configuration. Dedicated outlet and OCP walks cover measurements. |
| Vertiv Geist IMD3 | Firmware `6.3.0`, part `UU30007L`, serial `DUMMY-SN-0001`. `sysObjectID` = `1.3.6.1.4.1.21239.42.1.53`. Measurements under `v5.imd` `.21239.5.2`. One phase (`Phase A`), no breaker rows, six switched metered outlets. |

`sysObjectID` for the legacy Panduit and for Raritan was not captured. First implementation step on a live target is to record it. Expected prefixes, to be confirmed:

| Pack | `sysObjectID` prefix |
| --- | --- |
| `panduit_pdu` | `1.3.6.1.4.1.19536.16` (confirmed on the `.16` system walk) |
| `panduit_g5` | `1.3.6.1.4.1.19536.10` |
| `raritan_px` | `1.3.6.1.4.1.13742` |
| `geist_v5` | `1.3.6.1.4.1.21239.42` (confirmed: IMD3 `i03` is `.42.1.53`) |

---

## Four agents, one electrical model

The MIBs do not share a table layout. They do share the same physical objects.

```text
PDU
  inlet          one feed (Panduit "input", Raritan inlet, Geist pduMain total)
    phase        L1-N, L2-N, L3-N (Panduit phase, Raritan inlet pole, Geist pduPhase)
  breaker        branch / overcurrent protector (Panduit "group", Raritan OCP, Geist pduBreaker)
  outlet         C13 / C19 / combo, optionally switched
```

Live shape of the two fully identified units:

| | Panduit E42G05L (`.16`) | Raritan PX3-5730-V2 |
| --- | --- | --- |
| Phases | 3, type wye, names `Phase L1-N` … | 1 inlet, pole sensors per line |
| Breakers | 6 groups, 20.00 A rating, 6 outlets each | 6 OCPs |
| Outlets | 42, switched, metered | 36, metered; switch state not in the capture |
| Example inlet | 4.06 A, 727.2 W, 50.0 Hz, PF 0.775 | 6.868 A on inlet current sensor |
| Example outlet | `OUTLET 1`: 0.21 A, 229.9 V, 28.5 W | outlet 1: 0.317 A, 230 V, 71 W, PF 0.97 |

Legacy P36E09M (`.10`) is a G5 MS unit: inlet and breaker-group monitoring, per-outlet switching, and no per-outlet meter. Outlet current, VA, watts, watt-hours, power factor, and VAR are 0 on every outlet. That is the product, not a missed OID. Confirmed 2026-10-23 on `pdu-lab-1`, `pdu-lab-2`, and `pdu-lab-3` (`1.3.6.1.4.1.19536.10.1.5.1.1`, 1008 values each). Do not publish outlet current, watts, or VA. A 0 would look like an idle outlet. Slots 37–48 are omitted from inventory and from telemetry. This MIB has no outlet voltage column.

Geist IMD3 (VERTIV-V5-MIB, firmware 6.3.0) is one standalone unit (`deviceCount` 1). Phase and outlet tables are indexed by a single integer, not by `(pduId, child)`, so `pdu_id` and `inlet_id` are `"1"` on those series. Inlet totals live on `pduMainTable` index 1: meter type `wye(0)`, 4 W, 10 VA, power factor 40 (0.40), energy 172959 Wh (172.959 kWh). There is no inlet current or voltage object. One phase, `Phase A`: voltage 2313 decivolts (231.3 V), current 4 centiamps (0.04 A), 4 W, 10 VA, power factor 37 (0.37), the same 172.959 kWh. `pduBreakerTable` and `pduLineTable` are empty on this unit. Six outlets are switched and metered. Outlet 1 is 2345 decivolts (234.5 V), 0 A, 0 W, power factor 100 (1), energy 52176 Wh (52.176 kWh), switch state `on(1)`. The locked scrape is `fixtures/pdu/geist-imd3/`. No frequency, reactive power, lifetime energy, receptacle, rated amps, or breaker-status object in this MIB revision. Leave those labels and series absent. Do not publish `pduLineTable` (line current is not a canonical object). Firmware 6.3.0 also returns columns the 2020 MIB does not name (`pduMainEntry` 13–14, phase and outlet 25–28). One of them matches the JSON API CO2 counter. Do not walk them.

---

## Decisions

1. Four vendor packs (`panduit_pdu`, `panduit_g5`, `raritan_px`, `geist_v5`) emit the same `snmp_pdu_*` names.
2. The exporter stays read-only. Generator walks do not include outlet-control commands, energy-reset objects, or threshold-enable writes.
3. Numeric units are SI after scaling: amperes, volts, watts, volt-amps, vars, hertz, kilowatt-hours. Power factor is a 0–1 gauge.
4. Energy is a counter (it accumulates; a user reset is a counter reset). Panduit also has a lifetime counter that does not follow the resettable register.
5. Breaker is the canonical object. Panduit groups and Raritan overcurrent protectors both fill `snmp_pdu_breaker_*`.
6. Raritan values are scaled per row. Telemetry walks the four `*SensorDecimalDigits` columns, and the `decimal_digits_metric` transform divides each value by `10^digits` from the row with the same index. The pack's `decimal_digits_default` values are the digits seen on the walked PX3 (current 3, voltage 0, power factor 2, frequency 1) and apply only when the digits row is missing. A unit with other precision is read correctly without a pack change as long as its digits rows are walked; if they are missing, the default may not match the unit. A digits row outside 0–9 drops the series instead of falling back to the default.
7. Environment sensors (Panduit `19536.17`, Raritan external sensors) wait until a walk shows them. The truncated captures never reached those tables.
8. Daisy-chain index is the label `pdu_id`. Both walked units are standalone (`pdu_id="1"`).

---

## Canonical metrics

Authoritative list, once implementation starts, is [`deploy/normalize/classes/pdu/metrics.yaml`](../../deploy/normalize/classes/pdu/metrics.yaml). Prefix is locked: `snmp_pdu_*`.

Labels below are the full set. A pack leaves a label empty when that agent has no such object. `pdu_id` is always set.

### Identity (module `inventory`)

| Metric | Kind | Labels | Help |
| --- | --- | --- | --- |
| `snmp_pdu_system_info` | info | `pdu_id`, `manufacturer`, `model`, `serial_number`, `firmware_version`, `hostname`, `part_number`, `hw_rev`, `rating`, `rated_amps`, `rated_voltage_min`, `rated_voltage_max`, `rated_va_min`, `rated_va_max` | One series per PDU. `manufacturer` is `Panduit`, `Raritan`, or `Vertiv`. The `.16` string `Panduit` and the G5 string `PANDUIT` are both `Panduit`. `model` is the orderable model (`E42G05L`, `P36E09M`, `PX3-5730-V2`), not the long rating sentence. `hostname` is `sysName` when set. `rated_amps` is a plain number of amps (`32`). `rated_voltage_min` and `rated_voltage_max` are plain volts. `rated_va_min` and `rated_va_max` are plain VA (`21.1kVA` is `21100`). A single value sets min and max to the same number. A dedicated nameplate OID wins over a combined rating sentence. Nameplate strings that still contain a range or a unit are not published. |
| `snmp_pdu_inlet_info` | info | `pdu_id`, `id`, `name`, `input_type`, `rated_va`, `voltage_type` | The feed. `input_type`: `single_phase`, `split`, `delta`, `wye`. |
| `snmp_pdu_phase_info` | info | `pdu_id`, `inlet_id`, `id`, `name`, `rated_amps` | Line or line-to-neutral. When the agent has no phase rating and `snmp_pdu_system_info` `rated_amps` for that `pdu_id` is set (`32`), each phase gets that number. An agent-supplied phase rating is left as reported. The reverse is also true: when the system has no `rated_amps` and every phase of that `pdu_id` carries the same rating, the system takes that number. |
| `snmp_pdu_breaker_info` | info | `pdu_id`, `id`, `name`, `pole_type`, `rated_amps`, `phase_id`, `outlet_count` | Branch breaker. `pole_type`: `single`, `double`, `triple`, `virtual`, `fuse`. |
| `snmp_pdu_outlet_info` | info | `pdu_id`, `id`, `name`, `receptacle`, `rated_amps`, `phase_id`, `breaker_id`, `switchable` | Receptacle is a normalized token: `c13`, `c19`, `c13_c15`, `c13_c15_c19`, `nema_5_15r`, `nema_5_20r`, `other`. `switchable`: `true` or `false`. |

`snmp_pdu_system_info` is the join key for the target, same role as `snmp_switch_system_info`.

### Telemetry (module `telemetry`)

Gauges, unless noted. Labels are `pdu_id` plus the index labels of that object (`id`, and `inlet_id` on phases).

| Metric | Unit | Objects | Notes |
| --- | --- | --- | --- |
| `snmp_pdu_{inlet,phase,breaker,outlet}_current_amperes` | A | all four | |
| `snmp_pdu_{inlet,phase,breaker,outlet}_voltage_volts` | V | phase, breaker, outlet; inlet when the agent has it | Legacy G5 has phase and group voltage, not outlet voltage. |
| `snmp_pdu_{inlet,phase,breaker,outlet}_power_watts` | W | all four | Active power. |
| `snmp_pdu_{inlet,phase,breaker,outlet}_power_apparent_va` | VA | all four | |
| `snmp_pdu_{inlet,phase,breaker,outlet}_power_reactive_var` | var | where the agent has VAR | |
| `snmp_pdu_{inlet,phase,breaker,outlet}_power_factor` | 1 | where present | 0–1, not percent. |
| `snmp_pdu_{inlet,phase,breaker,outlet}_frequency_hertz` | Hz | where present | |
| `snmp_pdu_{inlet,phase,breaker,outlet}_energy_kwh` | kWh | counter | Resettable register. |
| `snmp_pdu_{inlet,phase,breaker,outlet}_lifetime_energy_kwh` | kWh | counter | Panduit only. Omit on Raritan, which has a single accumulator; that accumulator maps to `energy_kwh`. |
| `snmp_pdu_{inlet,phase,breaker}_load_ratio` | 1 | where the agent reports percent of rating | 0–1. Panduit `*LoadPercent` / 1000, because the textual convention is tenths of a percent (`80` → 0.080, `69` → 0.069). |
| `snmp_pdu_{inlet,phase,breaker,outlet}_power_health_info` | info | `health` | Panduit alarm severity on active power or current. Allowed: `OK`, `Warning`, `Critical`, `Unknown`. |
| `snmp_pdu_breaker_state_info` | info | `status` | `closed`, `open`, `unknown`. |
| `snmp_pdu_outlet_power_info` | info | `status` | `on`, `off`, `pending`, `unknown`. |

Health mapping:

| Source | Canonical |
| --- | --- |
| Panduit `cleared`, `informational` | `OK` |
| Panduit `warning`, `minor` | `Warning` |
| Panduit `major`, `critical` | `Critical` |
| Raritan sensor `normal` | `OK` |
| Raritan `belowLowerWarning`, `aboveUpperWarning` | `Warning` |
| Raritan `belowLowerCritical`, `aboveUpperCritical` | `Critical` |
| Raritan `unavailable` or missing | `Unknown` |

Do not derive health from thresholds ourselves. Publish the agent's own status enum.

Outlet power state:

| Source | Canonical |
| --- | --- |
| Panduit `.16` `active` / `inactive` | `on` / `off` |
| Legacy G5 `pdug5OutletControlStatus` `on(2)`, `pendingOn(4)` / `off(1)`, `pendingOff(3)` | `on`, `pending` / `off`, `pending` |
| Raritan `outletSwitchingState` `on` / `off` | `on` / `off` |
| Geist `pduOutletSwitchState` `on(1)` / `off(2)` | `on` / `off` |
| Geist `on2off(3)`, `off2on(4)`, `rebootOn(5)`, `rebootOff(6)` | `pending` |
| Geist `unavailable(7)` | `unknown` |

The Raritan `onOff` measurement column is not the switch state. On this PX3 that column is `0` on every outlet while current is non-zero. The MIB says the numeric value does not apply to sensors without a reading. Walk `outletSwitchingState` instead. `SensorStateEnumeration` `on(7)` is `on` and `off(8)` is `off`. The nl3-pdu1 walk is `7` on all 36 outlets.

---

## Scaling

Apply these in the normalize pack (`scale:`). Values are what the walked integers mean.

### Panduit new MIB (`PANDUIT-PDU-MIB`, `.16`)

Textual conventions are uniform:

| Convention | Scale | Live check |
| --- | --- | --- |
| Current (0.01 A) | 0.01 | outlet `21` → 0.21 A; inlet `406` → 4.06 A; phase rating `2400` → 24.00 A |
| Voltage (0.1 V) | 0.1 | outlet `2299` → 229.9 V |
| Wattage, VA, VAR (0.1) | 0.1 | inlet active `7272` → 727.2 W |
| Hertz (0.1 Hz) | 0.1 | inlet `500` → 50.0 Hz; outlet `499` → 49.9 Hz |
| Energy (0.1 kWh) | 0.1 | inlet `44120` → 4412.0 kWh |
| Percentage (0.1 percent) | 0.001 to get a 0–1 factor | power factor `775` → 0.775; load `80` → 0.080 |
| VoltAmps rating | 0.1, result is VA | `173000` → 17300 VA. The description says "KVA"; the textual convention and the arithmetic (240 V × 24 A × 3) agree with 0.1 VA. |

`panduitPduPartNumber` (`E42G05L`) is `model`. `panduitPduManufacturer` (`Panduit`) is `manufacturer`. `panduitPduNmcFwVersion` (`v1.2.8`) is `firmware_version`. `panduitPduHwVersion` is `hw_rev`. This MIB has no system voltage or current nameplate string. When the system row has no VA, `rated_va_min` and `rated_va_max` copy the inlet `panduitPduInputRating` (`17300`) only if every inlet of that PDU has that same rating. An inlet with no rating, or two inlets with different ratings, leaves the system VA empty. The three phases each report `panduitPduPhaseCurrentRating` `24`, so system `rated_amps` is `24`. The inlet `voltage_type` is `line_to_neutral` and `input_type` is `wye`, so `17300 / (3 × 24)` is the phase voltage, `240` V. System `rated_voltage_min` and `rated_voltage_max` are the line-to-line voltage, `240 × √3`, rounded to `416`. `√3` applies only for `wye` and `delta`, and only when that PDU has three distinct phase ids. Fewer phases leave the system voltage empty. A `single_phase` inlet that is also `line_to_neutral` keeps `VA / (phase count × amps)`. A live phase voltage, current, or VA reading is not a rating and is not copied.

### Panduit legacy G5 (`Panduit.MIB`, `.10`)

Units are per object, and a few comments disagree with the description. Use the interpretation that matches the live numbers.

| Object | Scale | Live check on the P36 capture |
| --- | --- | --- |
| `pdug5InputFrequency` | 0.1 Hz | `500` → 50.0 Hz. The SYNTAX comment says 0.001 Hz; the description says tenths. 50.0 Hz is the one that matches the other PDUs. |
| `pdug5InputPowerVA`, `pdug5InputPowerWatts` | 1 | `5947` VA, `5918` W |
| `pdug5InputTotalEnergy` | 1 kWh | `117830` |
| `pdug5InputResettableEnergy` | 0.001 kWh (source is Wh) | `117830414` Wh → 117830.414 kWh, matching the lifetime register |
| `pdug5InputPowerFactor` | 0.01 | `99` → 0.99 |
| Phase voltage (`.10.1.2.2`, 0.1 V) | 0.1 | `2285` → 228.5 V |
| Phase current rating | 0.01 A | `3200` → 32.00 A, matches the poll note "device reports 32A" |
| Group voltage | 0.1 V | MIB comment `Units 0.1 V` |
| Group VA, watts | 1 | column samples `532` VA, `513` W |
| Group current percent | 0.01 to get 0–1 | samples `14` → 0.14. Confirm against the object description during implementation; the walk was cut off inside this table. |
| Outlet current, watts, VA, VAR, Wh | — | 0 on every outlet. Not published. MS model has no per-outlet meter. |
| Outlet power factor | 0.01 | not in the dedicated walks |

`pdug5PartNumber` (`P36E09M`) is `model`. `pdug5Model` is the rating sentence (`346-415V, 32A, 22.0kVA, 50/60Hz`) and maps to `rating`, not `model`. There is no separate system voltage, current, or VA OID, so that sentence fills `rated_voltage_min` `346`, `rated_voltage_max` `415`, `rated_amps` `32`, and `rated_va_min` and `rated_va_max` `22000`. `50/60Hz` stays only in `rating`. Phase `rated_amps` still comes from `pdug5InputPhaseCurrentRating`. `pdug5Manufacturer` (`PANDUIT`) is `manufacturer` (`Panduit`). `pdug5FirmwareVersion` (`3.4.1`) is `firmware_version`.

### Raritan PDU2-MIB (`.13742.6`)

Measurements are one table indexed by `(pduId, outletId or poleId, sensorType)`, not one column per quantity. Filter with the existing `when:` label match. Scale is `10^(-digits)`, read per row from the matching `*SensorDecimalDigits` row in the same scrape. The digits observed for every outlet on this PX3, which are also the pack defaults:

| `sensorType` | Metric | Digits on this unit | Example |
| --- | --- | ---: | --- |
| `rmsCurrent(1)` | `current_amperes` | 3 | `317` → 0.317 A |
| `rmsVoltage(4)` | `voltage_volts` | 0 | `230` → 230 V |
| `activePower(5)` | `power_watts` | 0 | `71` → 71 W |
| `apparentPower(6)` | `power_apparent_va` | 0 | `73` → 73 VA |
| `powerFactor(7)` | `power_factor` | 2 | `97` → 0.97 |
| `activeEnergy(8)` | `energy_kwh` | 0, then ÷ 1000 | `13859949` Wh → 13859.949 kWh |
| `frequency(23)` | `frequency_hertz` | 1 | `499` → 49.9 Hz |

Inlet and outlet voltage use `rmsVoltage(4)`. On this PX3 that inlet reading is line-to-line (`399` → 399 V), which matches the 380–415 V nameplate. The inlet table has no `rmsVoltageLN` row, so `snmp_pdu_inlet_voltage_volts` stays on type 4.

Inlet-pole phase voltage uses `rmsVoltageLN(25)`, not type 4. Type 4 on these poles is line-to-line (`399`, `401`, `400`). Type 25 is line-to-neutral with 0 digits (`230`, `231`, `232`), the same quantity as Panduit phase voltage and as outlet voltage. Do not divide type 4 by √3.

Inlet current `6868` with 3 digits → 6.868 A. OCP current `3952` with 3 digits → 3.952 A. OCP `trip(15)` is a state, not a number; do not scale it into a gauge.

`outletRatedCurrent` and `overCurrentProtectorRatedCurrent` are display strings such as `16A` or `10A`. A join scale of 1 parses that string and drops a trailing `A`, so `rated_amps` is a plain number of amps on every pack (`10`, `16` here; Panduit already emits `10`, `16`, `20`, `24`, `32`). On this PX3 every breaker is `16A`. Nameplate current `32A` is `rated_amps` `32`. `pduRatedVoltage` and `pduRatedVA` split into `rated_voltage_min` `380`, `rated_voltage_max` `415`, `rated_va_min` `21100`, and `rated_va_max` `23000`. The agent strings (`380-415V`, `21.1-23.0kVA`) are not published. `kVA` is stored as VA.

The 2026-10-07 walk of `nl3-pdu1` fills the outlet and breaker labels the earlier capture missed. `outletPoleLine` is `lineL1(1)`, `lineL2(2)`, `lineL3(3)`, or `lineNeutral(4)`. Every outlet has two poles; pole 2 is neutral. `phase_id` is the other pole, and that line number is the inlet pole index (`1`, `2`, or `3`). Neutral is dropped. `outletReceptacleDescriptor` is `IEC 60320 C13` or `IEC 60320 C19` (`c13`, `c19`). `outletSwitchable` `true(1)` is `switchable=true`. `outletPowerSource` is a RowPointer at `overCurrentProtectorLabel`; `breaker_id` is the `overCurrentProtectorIndex` at the end of that OID. A pointer at an inlet or a transfer switch leaves `breaker_id` empty. `overCurrentProtectorPoleLine` is the breaker `phase_id`: C1 and C4 are line 1, C2 and C5 are line 2, C3 and C6 are line 3. `lineNeutral(4)` is dropped, the same way an outlet's neutral pole is dropped.

Nameplate OIDs `pduRatedVoltage`, `pduRatedCurrent`, and `pduRatedVA` map onto `rated_voltage_min`/`rated_voltage_max`, `rated_amps` (`32`), and `rated_va_min`/`rated_va_max`. The inlet pole table has no current rating, so L1, L2, and L3 take `rated_amps` from that nameplate current. Firmware is the main-controller version `3.3.10.5-43736` (the walk's `.6.3.2.3.1.6.1.1.1`), not the outlet-controller image.

Ignore sensor types that are absent on this unit (`peakCurrent`, `reactivePower`, `apparentEnergy`, and the environmental types). Add them only after a walk shows non-unavailable rows.

### Vertiv Geist (`VERTIV-V5-MIB`, `.21239.5`)

UNITS on the 2020-07-20 MIB, checked against the IMD3 walk. Phase, breaker, and outlet columns use the same scales.

| Object | Scale | Live check on the IMD3 |
| --- | --- | --- |
| `pduPhaseVoltage`, `pduBreakerVoltage`, `pduOutletMeterVoltage` | 0.1 V (decivolts) | phase `2313` → 231.3 V; outlet 1 `2345` → 234.5 V |
| `pduPhaseCurrent`, `pduBreakerCurrent`, `pduOutletMeterCurrent` | 0.01 A (centiamps) | phase `4` → 0.04 A |
| `pduTotalRealPower`, `pduPhaseRealPower`, `pduBreakerRealPower`, `pduOutletMeterRealPower` | 1 W | inlet and phase `4` → 4 W |
| `pduTotalApparentPower` and the phase, breaker, and outlet apparent-power columns | 1 VA | inlet `10` → 10 VA |
| `pduTotalPowerFactor` and the phase, breaker, and outlet power-factor columns | 0.01 (agent reports percent) | inlet `40` → 0.40; phase `37` → 0.37; outlet `100` → 1 |
| `pduTotalEnergy` and the phase, breaker, and outlet energy columns | 0.001 kWh (source is Wh) | inlet `172959` → 172.959 kWh; outlet 1 `52176` → 52.176 kWh |

`pduMeterType` is `wye(0)` or `delta(1)`. This unit is `wye`. There is no `single_phase` or `split` value. `productModelNumber` (`MUU3EGZ0-06L137-1C14A9A00-S-SALES`) is `model`. `productPartNumber` (`UU30007L`) is `part_number`. `productVersion` (`6.3.0`) is `firmware_version`. `productManufacturer` (`Vertiv`) is `manufacturer`. `productSerialNumber` (`DUMMY-SN-0001`) is `serial_number`. `hostname` is `sysName`. This MIB has no nameplate voltage, current, or power strings and no hardware revision, so those labels stay empty.

Do not add `GEIST-IMD-MIB` to `deploy/mibs.lock`. That 2012 file is the same numeric tree (`geist.5.2`) under a module identity that also claims `{ enterprises 21239 }`. It does not define `i03`. `VERTIV-V5-MIB` is the file this firmware speaks.

---

## Walk scope

Column walks, same style as [`deploy/generators/switch_dell_os10.yml`](../../deploy/generators/switch_dell_os10.yml). Do not walk the enterprise root. The captures that did (`--limit 400` / `--limit 600`) stopped before the tables we still need, and a full Raritan log tree is large.

MIBs are not checked in. `deploy/scripts/download_mibs.sh` installs them into `.cache/mibs/` from the sources in `deploy/mibs.lock` (see [docs/MIBS.md](../MIBS.md)). Files:

| File | Module |
| --- | --- |
| `PANDUIT-PDU-MIB.mib` (manual download) | `panduitPdu` = `.19536.16` (2025) |
| `Panduit.MIB` (PANDUIT-MIB) | `g5` = `.19536.10` (G5, 2025-02-14) |
| `raritan_PDU2-MIB.txt` (PDU2-MIB) | `pdu2` = `.13742.6` (PX2/PX3, 2024-10-07) |
| `VERTIV-V5-MIB` | `vertiv` = `.21239` ; instrumentation `v5.imd` = `.21239.5.2` ; `i03` = `.21239.42.1.53` (2020-07-20) |

`raritan_ASSETMANAGEMENT-MIB.txt` is asset tags. Out of scope.

### `panduit_pdu` — `.19536.16`

Inventory:

- `1.3.6.1.2.1.1` system (hostname, location, contact, object id)
- `panduitPduIdentTable` columns 2–19 (name through outlet count), skip `RowStatus`
- `panduitPduInputIdentTable`
- `panduitPduPhaseIdentTable` (name, rating, measurement type)
- `panduitPduGroupIdentTable` (name, type, breaker rating, phase, outlet count)
- `panduitPduOutletIdentTable`

Telemetry:

- `panduitPduDataTable` status
- `panduitPduInputDataTable` except `ResetEnergyTime`
- `panduitPduPhaseDataTable` measurement columns, not the `HCL` / `HWL` / `LWL` threshold block
- `panduitPduGroupDataTable` the same way, plus `panduitPduGroupBreakerState`
- `panduitPduOutletDataTable` except `ResetEnergyTime`

Skip `panduitPduOutletControlTable` command columns. `panduitPduOutletPowerState` is already on the data table. Skip `panduit.13` alarm catalog, `panduit.15` access control (door pins, beacon), and `panduit.17` sensors until a sensor walk exists.

Indexed as `(panduitPduIndex, childIndex)`. Both become labels `pdu_id` and `id`.

The 2026-10-07 walks of `nl1-pdu1` and `nl2-pdu2` are the same 42 outlets. `panduitPduOutletType` follows `OutletType`: `c13c15(3)` is `c13_c15` and `c13c15c19(4)` is `c13_c15_c19`. Those codes are not `pdug5OutletType` (G5 value 3 is `nema_5_20r`). Odd outlets are 10 A and even outlets are 16 A. Every outlet is `enabled(1)`, so `switchable=true`. `panduitPduOutletGroupNumber` is `breaker_id`.

### `panduit_g5` — `.19536.10.1`

Inventory: `pdug5IdentTable` including `pdug5HWVersion` (`hw_rev`; `1.5` on this P36E09M), input type, phase identity, `pdug5Group` name/type/rating/outlet count/voltage measurement type, `pdug5Outlet` name/type/rating/branch, and `pdug5OutletControlSwitchable` (read-only; not the on/off command).

The 2026-10-07 walk of `pdu-lab-1` has 48 outlet indexes and 12 group indexes. Outlets 1–36 are real: type `iecC19(2)` is `c19` at 16 A and type `iecC13(1)` is `c13` at 10 A (the rating column is centiamps, scale 0.01). `pdug5OutletBranch` is `breaker_id` 1–6, six outlets each. `pdug5OutletControlSwitchable` is `notSwitchable(2)` on every real outlet, so `switchable=false`. Outlets 37–48 and groups 7–12 are empty slots: type 0, rating 0, branch 0, and no name. Inventory omits them. Type 0 is not a receptacle or a pole type, so those series are not published. `pdug5GroupOutletCount` is `outlet_count` (6 on breakers 1–6, 0 on the empty slots). `pdug5GroupVoltageMeasType` is breaker `phase_id`: `phase1toN(2)` is phase 1, `phase2toN(3)` is phase 2, `phase3toN(4)` is phase 3. Value 0 is an empty slot and stays absent. Line-to-line codes 5–7 are not a single `phase_id` and stay absent. `pdug5InputPhaseVoltageMeasType` uses the same codes and is the phase `name`: `L1-N`, `L2-N`, `L3-N`. There is no phase name string.

Telemetry: input scalars and the phase measurement table (voltage, current, VA, watts, watt-hours, power factor, VAR); group type, voltage, current, VA, watts, watt-hours, power factor, VAR, breaker status. Phase VA, watts, and VAR are scale 1. Phase watt-hours are scale 0.001 kWh, the same as the group energy column. Phase power factor is scale 0.01. Do not walk phase columns 31–43: the agent returns them under a one-part index, and the MIB index is `{pdug5IdentIndex, pdug5InputPhaseIndex}`. A group whose type is 0 is omitted from `snmp_pdu_breaker_info` and from the breaker gauges. `pdug5GroupBreakerStatus` `breakerOn(2)` is `closed`, `breakerOff(3)` is `open`, and `notApplicable(1)` is `unknown`. Value 0 is an empty slot and is omitted from `snmp_pdu_breaker_state_info`. Do not publish outlet current, watts, or VA. On an MS P36E09M those columns are 0 because the outlet is not metered, and a 0 series would look like a real idle reading. Walk `pdug5OutletControlStatus` (`.10.1.5.2.1.1`, read-only) as `snmp_pdu_outlet_power_info`. `off(1)` is `off`, `on(2)` is `on`, and `pendingOff(3)` and `pendingOn(4)` are `pending`. Value 0 is an empty slot and is omitted. This is not `pdug5OutletControlSwitchable`. Skip the control command columns (`OffCmd`, `OnCmd`, `RebootCmd`, `Command`), threshold columns, and `pdug5Environment` until walked.

`Panduit.MIB` is comment-heavy. Generate with the repo's existing `--no-fail-on-parse-errors`. If the generator cannot resolve `pdug5` because `g5` is a `MODULE-IDENTITY` under a messy header, add the numeric OIDs in the generator file (they are stable: ident `.10.1.1`, input `.10.1.2`, group `.10.1.3`, outlet `.10.1.5`).

### `raritan_px` — `.13742.6`

Inventory:

- system group
- `nameplateTable` (manufacturer, model, serial, rated voltage/current/frequency/power)
- `unitConfigurationTable` columns for outlet count and the name (`pdu` in the capture)
- main-controller firmware under the controller table (confirm the object name is the firmware string above when the MIB compiles)
- `inletConfigurationTable` label. `inletPoleCount` is `input_type`: `2` is `single_phase`, `3` is `delta`, `4` is `wye` (this PX3). `inletPlugDescriptor` is extra text and is not a canonical label.
- `inletPoleConfigurationTable` line labels. `lineNeutral` (4) is not a phase: `snmp_pdu_phase_info` keeps `L1`, `L2`, and `L3` only.
- `overCurrentProtectorConfigurationTable` label, `overCurrentProtectorRatedCurrent`, and `overCurrentProtectorType` (`pole_type`: `1` single, `2` double, `3` triple, `4` and `5` fuse). This PX3 is `ocpBREAKER1POLE(1)` on all six breakers.
- `overCurrentProtectorPoleLine` (`phase_id`; one pole per breaker on this PX3)
- `outletConfigurationTable` `outletLabel` (the factory name, `"1"` through `"36"` on this PX3; `outletName` is blank), `outletReceptacleDescriptor`, `outletRatedCurrent`, `outletSwitchable`, `outletPowerSource`
- `outletPoleLine`. `lineNeutral(4)` is not `phase_id`
- `outletSensorDecimalDigits`, `inletSensorDecimalDigits`, `inletPoleSensorDecimalDigits`, `overCurrentProtectorSensorDecimalDigits` for the sensor types in the scaling table. The telemetry module walks them too, for per-row scaling.

Telemetry:

- `measurementsInletSensorValue` and `State` for types 1, 4, 5, 6, 7, 8, 23
- `measurementsInletPoleSensorValue` and `State` for type 1 (current) and type 25 (`rmsVoltageLN`, phase voltage). Type 4 on these poles is line-to-line and is not the phase voltage metric.
- `measurementsOverCurrentProtectorSensorValue` and `State` for type 1, plus trip state type 15 as breaker status if the state enum is `open`/`closed`
- `measurementsOutletSensorValue` and `State` for types 1, 4, 5, 6, 7, 8, 23
- `outletSwitchingState` only (read). Do not walk `switchingOperation` (read-write)

Skip logs, threshold tables, external sensors, transfer switches, asset tags, and server-reachability.

On this PX3 the outlet measurement table is 36 outlets × 8 sensor types. Walking the whole `outletSensorMeasurementsTable` is acceptable. Walking `logOutlet` is not.

### `geist_v5` — `.21239.5.2`

Discovery prefix is `1.3.6.1.4.1.21239.42` (`common.identity`), not the whole enterprise. Instrumentation walks stay under `.21239.5.2`.

Inventory:

- system group (`sysName` is `hostname`)
- `productManufacturer`, `productModelNumber`, `productPartNumber`, `productSerialNumber`, `productVersion`
- `pduMainName`, `pduMeterType`, `pduTotalName`
- `pduPhaseName`, `pduBreakerName`, `pduOutletMeterName`

Telemetry:

- `pduTotalRealPower`, `pduTotalApparentPower`, `pduTotalPowerFactor`, `pduTotalEnergy` as the inlet
- `pduPhaseVoltage`, `pduPhaseCurrent`, `pduPhaseRealPower`, `pduPhaseApparentPower`, `pduPhasePowerFactor`, `pduPhaseEnergy`
- the same measurement columns on `pduBreakerTable` (empty on this IMD3; walked so a unit that has breakers fills `snmp_pdu_breaker_*`)
- `pduOutletMeterVoltage`, `pduOutletMeterCurrent`, `pduOutletMeterRealPower`, `pduOutletMeterApparentPower`, `pduOutletMeterPowerFactor`, `pduOutletMeterEnergy`
- `pduOutletSwitchState` only (read)

Do not walk `pduOutletSwitchControl`, the on/off/reboot delay columns, `pduOutletSwitchPoaAction`, `pduOutletMeterReset`, min/max/peak columns, crest factor, phase balance, `pduLineTable`, or the unnamed 6.3.0 columns past the 2020 MIB. Remote temperature, humidity, door, and analog sensors stay out until an environment pack exists.

`pdu_id` on the inlet is `pduMainIndex`. Phase and outlet tables have no PDU index, so `pdu_id` and phase `inlet_id` are the constant `"1"`. Receptacle, `rated_amps`, `phase_id`, `breaker_id`, and `switchable` stay empty: this MIB has no such objects. Outlet on/off is `snmp_pdu_outlet_power_info`.

---

## How it lands in this repo

No new Go types. Discovery already maps `sysObjectID` → `profile.yaml` → module name.

| Piece | Path |
| --- | --- |
| Metric contract | `deploy/normalize/classes/pdu/metrics.yaml` |
| Enums (`health`, `receptacle`, `input_type`, `breaker_status`, `outlet_power`) | `deploy/normalize/classes/pdu/enums.yaml` if class-local, else `deploy/normalize/enums.yaml` for `health` values already shared |
| Packs | `deploy/normalize/classes/pdu/vendors/{panduit_pdu,panduit_g5,raritan_px,geist_v5}/` copied from `vendors/_template/` |
| Generators | `deploy/generators/pdu_{panduit,panduit_g5,raritan_px,geist_v5}.yml` |
| Generated modules | Class-prefixed: `pdu_panduit_{inventory,telemetry}`, `pdu_panduit_g5_{inventory,telemetry}`, `pdu_raritan_px_{inventory,telemetry}`, `pdu_geist_v5_{inventory,telemetry}`. The `.16` pack does not repeat `pdu` in the vendor segment. Merged by `deploy/regenerate.sh` the same way `switch_dell_os10` is merged |
| Fixtures | `fixtures/pdu/{panduit-e42g05l,panduit-p36e09m,raritan-px3-5730-v2}/` |
| Tests | `go test ./internal/normalize/...` |

`deploy/regenerate.sh` writes `deploy/generated/{server,switch,pdu}_*.yml` and merges every `telemetry` module into `deploy/snmp_telemetry.yml`. Other modules, including `server_lenovo_pcie`, go into `deploy/snmp_inventory.yml`. Do not hand-edit those two files.

Profile identity OIDs (for the discover probe, not for the metric labels):

| Pack | `product_name_oid` | `serial_number_oid` |
| --- | --- | --- |
| `panduit_pdu` | `panduitPduPartNumber.1` = `1.3.6.1.4.1.19536.16.1.2.1.1.5.1` | `...1.2.1.1.6.1` |
| `panduit_g5` | `pdug5PartNumber` for pdu index 1 | `pdug5SerialNumber` for that row |
| `raritan_px` | `pduModel` for `pduId` 1 | `pduSerialNumber` for that row |
| `geist_v5` | `productModelNumber.0` = `1.3.6.1.4.1.21239.5.2.1.8.0` | `productSerialNumber.0` = `1.3.6.1.4.1.21239.5.2.1.10.0` |

`sysDescr` on the new Panduit is the generic string `Panduit Power Distribution Unit (PDU)`, so it cannot be the product name.

Normalize mappings follow the switch telemetry pack: one canonical name, `sources[].metric` set to the MIB object, `scale`, `enum`, and `labels`. Raritan adds `when: { label: sensorType, equals: "<n>" }` and emits one canonical series per sensor type. `join_info` attaches outlet name, receptacle, and `rated_amps` from the inventory tables onto telemetry series that only carry indexes. That join already exists (`EnrichByLabel` / `join_info`); use it instead of a PDU-specific code path.

---

## Generic MIBs

No standard power MIB belongs in these packs. The only generic walk is SNMPv2-MIB `system` (`1.3.6.1.2.1.1`), already listed under inventory, for `sysObjectID`, `sysName`, `sysLocation`, and `sysContact`.

The new Panduit publishes `sysORTable`. The modules it claims are SNMP framework, VACM, IP, TCP, UDP, SNMP notification, and notification log. It does not claim a power or entity MIB. The vendor MIB imports are the same story: `SNMPv2-SMI`, `SNMPv2-TC`, and `sysName` / `sysLocation` / `sysContact` from RFC 1213. Nothing from UPS-MIB, ENTITY-MIB, ENTITY-SENSOR-MIB, or ENERGY-OBJECT-MIB.

| MIB | OID | Why it stays out |
| --- | --- | --- |
| UPS-MIB (RFC 1628) | `mib-2.33` | UPS object model (battery, bypass, output source). A metered rack PDU is not a UPS, and this agent does not advertise it. |
| ENTITY-MIB (RFC 6933) | `mib-2.47` | Not in `sysORTable`. Serial, model, and FRU names are already on the enterprise identity tables. |
| ENTITY-SENSOR-MIB (RFC 3433) | `mib-2.99` | The usual generic sensor table (amps, volts, watts). Not advertised here, and not what these firmware builds fill. Outlet and inlet readings are in the enterprise measurement tables. |
| ENERGY-OBJECT-MIB (RFC 7460) | `mib-2.229` | IETF energy/power objects. The 2018 Raritan and 2023/2025 Panduit MIBs do not import it, and the walked agent does not advertise it. |
| POWER-ETHERNET-MIB (RFC 3621) | `mib-2.105` | PoE ports, not rack outlets. |

Do not add IF-MIB either. These PDUs do not model outlets as interfaces.

---

## Out of scope

- SNMP SET: outlet on/off, reboot, energy reset, threshold edits.
- Traps and the alarm-description catalogs.
- Threshold configuration objects (the `HCL`/`HWL`/`LWL` blocks and Raritan threshold tables).
- Door, beacon, and user-PIN objects under Panduit access control `.15`.
- Raritan asset tags, transfer switches, and server power control.
- Computing load percent when the agent does not report it.
- Server Technology. APC, Eaton and Liebert are covered by the packs in [APC, Eaton and Vertiv Liebert packs](#apc-eaton-and-vertiv-liebert-packs), not by captures in `fixtures/pdu/`.
- Geist remote temperature, humidity, door, and analog sensors.
- Geist `GEIST-IMD-MIB` (2012). It duplicates `.21239.5.2` and cannot be loaded beside `VERTIV-V5-MIB`.

---

## APC, Eaton and Vertiv Liebert packs

Three packs written from the MIBs and checked against LibreNMS snmpsim
recordings (GPL, not copied into this repo) plus synthetic walks in
`internal/normalize/testdata/synthetic/pdu-{apc_pdu,eaton_pdu,vertiv_liebert_pdu}/`.
All three vendors put UPSes under the same enterprise OID, so each pack sets
`requires_oid` to a subtree only the PDU agent answers.

| Pack | MIB | sysObjectID | `requires_oid` | `pdu_id` |
|------|-----|-------------|----------------|----------|
| `apc_pdu` | PowerNet-MIB `rPDU2` | `318.1.3.4` (rack PDU products only) | `318.1.1.26` | rPDU2 `Module` (user PDU number, 1-4 in a linked group) |
| `eaton_pdu` | EATON-EPDU-MIB | `534.6.6.7` | `534.6.6.7` | `strappingIndex + 1` (host unit is 0) |
| `vertiv_liebert_pdu` | LIEBERT-GP-PDU-MIB `lgpPdu` | `476.1.42` (RPC2 cards report this bare OID for PDUs and UPSes) | `476.1.42.3.8` | `lgpPduEntryIndex` |

Electrical mapping:

| Canonical | APC rPDU2 | Eaton ePDU | Liebert lgpPdu |
|-----------|-----------|------------|----------------|
| inlet | device status row, id `1` | `inputTable` / `inputTotalPowerTable` | power source (`lgpPduPs`) |
| phase | `rPDU2PhaseStatus` (id = phase number) | input current/voltage/power rows; id from the row's measurement type | power-source line (`lgpPduPsLine`) |
| breaker | bank (`rPDU2Bank`) | group (breaker or outlet section; user-defined groups skipped) | receptacle branch (`lgpPduRb`) |
| outlet | `rPDU2OutletMetered` / `rPDU2OutletSwitched` (id = outlet number) | `outletTable` | receptacle (`lgpPduRcp`), id `<branch>.<receptacle>` |
| sensors | `rPDU2SensorTempHumidity` | `temperatureTable`, `humidityTable` | `lgpPduAuxMeas` |

Scaling: APC power is 0.01 kW, apparent power 0.01 kVA, current 0.1 A, energy
0.1 kWh, power factor 0.01; outlet power is W; -1 means unsupported and is
dropped. Eaton current, voltage are mA, mV, power factor 0.001, energy Wh,
frequency 0.1 Hz, humidity 0.1 %RH, temperature 0.1 degree in the unit's
`temperatureScale` (converted from Fahrenheit when that is 1); negative means
not available and is dropped. Liebert voltage is 0.1 V (`*Tenths`), current
0.01 A (`*Hundredths`), power factor 0.01, energy 0.1 kWh; a zero power factor
is dropped (the MPH2 recording reports `lgpPduPsEntryPfTotal` 0 with 514 W).

Environment probes use four metrics added for these packs:
`snmp_pdu_sensor_info{pdu_id,id,type,name}` (one row per measurement, `type`
temperature or humidity), `snmp_pdu_sensor_temperature_celsius`,
`snmp_pdu_sensor_humidity_ratio` (0-1), and
`snmp_pdu_sensor_health_info{pdu_id,id,type,health}`.

Known gaps:

- APC: three-phase `input_type` is left unset (rPDU2 gives the phase count, not
  wye or delta). `outlet_info` comes from the switched-outlet table only, so
  metered-only outlet PDUs (AP88xx) have outlet gauges without `outlet_info`.
  System identity joins rPDU2Ident and rPDU2DeviceProperties by table position.
  The older `rPDU` tables (pre-rPDU2 firmware) are not read. ISX floor PDUs
  (`318.1.3.15`) are not rack PDUs and are not claimed. The LibreNMS recordings
  hold only the device, phase and sensor status rows, so identity, banks and
  outlets were checked on the synthetic walk only.
- Eaton: the older ePDU agent (`534.6.6.6`, EATON-EPDU-PU-SW-MIB) is not
  covered. `outlet_info` has no `breaker_id` (`outletParentOID` is a row pointer).
  On `eatonpdu_daisychain` the measurement-type columns were not recorded, so
  per-phase current and voltage are absent there.
- Liebert: the system serial is `lgpPduEntrySerialNumber`, which the MPH2
  recording does not include; branch/receptacle thresholds and aux-sensor
  threshold states are not read, so Liebert sensors have no health rows.

---

## Capture gaps to close on the first live pass

These do not block writing the packs. They block calling a pack done.

| Gap | Why it matters |
| --- | --- |
| `sysObjectID` on the P36 and the PX3 | Discovery keys off it. Those walks started at the enterprise OID. |
| Legacy G5 walk stopped inside the group table | Phase current and group current columns are only partly visible. Re-walk `.10.1.2` and `.10.1.3` without `--limit`. |
| New Panduit enterprise walk stopped before outlets and before `.17` sensors | Outlet metrics are proven on the dedicated outlet walks, not on that enterprise walk. Sensor table is unproven everywhere. |
| Raritan outlet names and `outletSwitchingState` | Closed. `outletLabel` is `"1"`–`"36"` and `outletSwitchingState` is `on(7)` on nl3-pdu1. |
| `PX3-5730V-V2` (4 units) | Assumed same PDU2-MIB. Confirm `sysObjectID` and that outlet sensor digits match. |
| Panduit unit with no reported model | One device in the poll. Identify it before adding a fourth pack. |
| Raritan energy magnitude | ~1.4×10^7 Wh on a 71 W outlet is years of accumulation, and digits are 0 on every outlet. Treat as watt-hours unless a live unit shows a different `outletSensorUnits` value. |

---

## Implementation plan

Each step is done when the check on the right passes. Do not start a step by inventing OIDs the captures do not contain.

1. Record `sysObjectID` for one E42, one P36, and one PX3, and finish the truncated walks listed above. Check: the three prefixes in the discovery table are either confirmed or corrected in this doc before packs are written.
2. List the MIB files in `deploy/mibs.lock` so `download_mibs.sh` installs them. Check: `snmp_exporter` generator lists `panduitPduOutletActPower`, `pdug5InputPowerWatts`, and `measurementsOutletSensorValue`.
3. Fill `classes/pdu/metrics.yaml` and enums from the tables in this doc. Check: `deploy/scripts/coverage_report.go` sees the PDU class, and every name here is present.
4. Add `pdu_raritan_px.yml` and the `raritan_px` pack for inlet, phase (inlet pole), breaker (OCP), and outlet. Check: a fixture built from `raritan_outlet_values.txt` plus `raritan_outlet_digits.txt` yields outlet 1 current `0.317`, voltage `230`, power `71`, power factor `0.97`, energy `13859.949` kWh.
5. Add `pdu_panduit.yml` and the `panduit_pdu` pack. Check: fixture from `panduit_outlet_data.txt` / `panduit_outlet_ident.txt` yields `OUTLET 1` at `0.21` A, `229.9` V, `28.5` W, PF `0.568`, and the inlet row from `panduit_walk_before.txt` at `4.06` A and `727.2` W.
6. Add `pdu_panduit_g5.yml` and the `panduit_g5` pack for system, inlet, phase, and breaker. Check: fixture from `panduit_walk_after.txt` yields model `P36E09M`, inlet `5918` W, and phase voltage `228.5` V. No outlet current, watts, VA, or voltage gauges. `snmp_pdu_outlet_power_info` is the outlet control status and is allowed.
7. Run `deploy/regenerate.sh`. It already generates `pdu_*.yml` and merges those modules into `deploy/snmp_{inventory,telemetry}.yml`. Check: generated module names match `profile.yaml` `modules:`.
8. Point README and `classes/pdu/README.md` at this doc. Check: the class table no longer says the PDU prefix is only a stub, once the packs exist.
9. Add `pdu_geist_v5.yml` and the `geist_v5` pack from the IMD3 walk above. Check: `fixtures/pdu/geist-imd3/` yields phase current `0.04` A, phase voltage `231.3` V, inlet energy `172.959` kWh, outlet 1 energy `52.176` kWh, meter type `wye`, and no breaker series.

Environment sensors and `PX3-5730V-V2` are follow-ups after step 1 shows data for them. They are not part of the first merge.

---

## Test plan

- Unit: `go test ./internal/normalize/...` with the three fixtures. Golden files lock the scaled numbers in the checks above, not just metric presence.
- Digits guard: the Raritan fixture fails if `outletSensorDecimalDigits` for sensor types 1, 4, 5, 6, 7, 8, 23 is not uniform across outlets.
- Omit: legacy G5 fixture has outlet rows in the raw scrape and zero `snmp_pdu_outlet_current_amperes` series.
- Discovery: table test that `.19536.16` selects `panduit_pdu` and does not select `panduit_g5`, and that `.21239.42.1.53` selects `geist_v5`.
- Generator: `./deploy/regenerate.sh` completes with `--no-fail-on-parse-errors` and the three module pairs appear in the merged YAML.
- Live, after the packs are in: one scrape each of E42, P36, and PX3 with `module=inventory` and `module=telemetry`. Confirm `sysObjectID`, Raritan outlet names, and `outletSwitchingState`. Refresh `fixtures/pdu/` from that scrape (`fixtures/scripts/scrape_testdata.sh` already allows the `snmp_pdu_` prefix).
