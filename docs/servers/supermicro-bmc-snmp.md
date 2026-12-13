# Supermicro BMC over SNMP (experimental)

Vendor pack `supermicro` (`deploy/normalize/classes/server/vendors/supermicro/`),
snmp_exporter modules `server_supermicro_telemetry` / `server_supermicro_inventory`
(`deploy/generators/server_supermicro.yml`).

**Status: experimental.** Checked against LibreNMS recordings of X10SLE-HF, X11 and
X11SPW BMCs and against a synthetic walk; not yet against a live device.

## MIBs

| MIB | Enterprise | Used for |
|-----|-----------|----------|
| `ATEN-IPMI-MIB` | 21317 (ATEN, the BMC firmware vendor) | Sensors, PSUs, FRU identity, BMC/BIOS versions, CPU/DIMM, RAID controller/drives/volumes |
| `SUPERMICRO-HEALTH-MIB` (+ `SUPERMICRO-SMI`) | 10876 | Typed sensor table with status, all-in-one health rollup. Walked as well; none of the recorded BMCs answer it |

## Detection

| Board generation | sysObjectID | How the pack is chosen |
|------------------|-------------|------------------------|
| X11 and later | `1.3.6.1.4.1.21317` | sysObjectID prefix |
| X9 / X10 | `1.3.6.1.4.1.8072.3.2.10` (net-snmp Linux) | Fallback 25 |

Both paths need `requires_oid: 1.3.6.1.4.1.21317.1.3.1` (the ATEN sensorTable).
Enterprise 10876 is not claimed because Supermicro switches use it too. The fallback
order is UPS (10), switch (20), supermicro (25), server_generic (30).

## Sensors

The ATEN `sensorTable` has no type or unit column. Readings and thresholds are decimal
strings ("32.000") in the sensor's own unit. The generator derives
`sensorIDStringKind` from the sensor name with a `regex_extract`, in this order:

| Kind | Name pattern | Canonical metrics |
|------|--------------|-------------------|
| 1 | contains `temp` | `snmp_server_thermal_sensor_temperature` and the six temperature thresholds |
| 2 | contains `fan` | `snmp_server_thermal_fan_speed_rpm`, fan lower noncritical/critical thresholds |
| 5 | contains `intru` | `snmp_server_intrusion_info` (`status` Normal / HardwareIntrusion) |
| 4 | contains `status`, `power`, `watt`, `curr`, `amp` | not published (discrete or unknown unit) |
| 3 | any other name with a `V`/`v` (12V, 5VCC, VBAT, Vcpu1, P1V8_PCH, ...) | `snmp_server_power_voltage_output` and the six voltage thresholds |

Threshold mapping: `unc/uc/unr` are upper noncritical/critical/fatal, `lnc/lc/lnr` lower.
The BMC reports absent temperature sensors as 0, so zero temperatures are dropped. Fans
keep 0 RPM, since a stopped fan is what an alert should see (absent fan headers also read 0).

`psuTable` gives per-PSU health (`psuStatus`), input volts, input watts
(`snmp_server_powersupply_input_watts`), output watts, input current
(`snmp_server_power_sensor_amperes`), and PSU temperatures and fans (named `PSU<n> Temp1`,
`PSU<n> Fan1`; zero values dropped).

## Health

ATEN-IPMI-MIB has no health rollup and no per-sensor status. Health comes from:

- `psuStatus` (fail/good) for `snmp_server_powersupply_health_info`,
- the RAID tables: drive firmware state for `snmp_server_drive_health_info` and volume state
  for `snmp_server_storage_volume_health_info`,
- SUPERMICRO-HEALTH-MIB, when the agent has it: `smHealthAllinoneStatus` for
  `snmp_server_chassis_health_info` and `smHealthMonitorStatus` for per-sensor health.

Compare readings with the published thresholds to alert on sensors.

## Inventory

`snmp_server_system_info` comes from the IPMI FRU product area. Many boards leave
`productName` empty and put the system model in `productPartNumber` (e.g. SYS-5029P-WTR),
so `model` falls back to the part number. Also published: `chassis_info` (chassis FRU),
`component_fru_info` id `board` (motherboard FRU), `bmc_info` (`major.minor.build`, e.g.
1.74.11), `bios_info`, `processor_info`, `memory_info`, `powersupply_info`,
`storage_controller_info`, `drive_info`, `storage_volume_info`.

## Known gaps

- Sensor kind is a name heuristic. A sensor whose name matches none of the patterns is not
  published. Names keep the BMC's trailing space padding (`"AOC_NIC Temp   "`).
- No per-sensor health from ATEN-IPMI-MIB. There is no chassis rollup unless the agent has
  SUPERMICRO-HEALTH-MIB.
- X9/X10 BMCs have no `bmcBuildVesion`, so `bmc_info` has no `firmware_version` there. The
  X10SLE-HF recording has no `sensorIDString` column, so no sensors classify. Check this
  against a live X10.
- Threshold rows are published for absent (zero-reading) temperature sensors.
- Supermicro BMCs also speak Redfish, which has typed sensors with health. Prefer Redfish
  where it is available.
