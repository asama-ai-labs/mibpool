# Generic BMC fallback (`server_generic`)

Vendor pack `server_generic` (`deploy/normalize/classes/server/vendors/server_generic/`),
snmp_exporter modules `server_generic_telemetry` / `server_generic_inventory`
(`deploy/generators/server_generic.yml`). Standard MIBs only.

## Detection

No sysObjectID. The profile has `fallback: 30` and
`requires_oid: 1.3.6.1.2.1.99.1.1` (ENTITY-SENSOR-MIB `entPhySensorTable`). Fallbacks are
tried in ascending order after every sysObjectID match has failed:

| Order | Pack | requires_oid |
|-------|------|--------------|
| 10 | UPS fallback | UPS-MIB |
| 20 | switch fallback | BRIDGE-MIB |
| 25 | `supermicro` | ATEN sensorTable |
| 30 | `server_generic` | entPhySensorTable |

So a `server_generic` match means the device's sysObjectID is not claimed, it answers no
UPS-MIB, BRIDGE-MIB or ATEN sensorTable, and it has ENTITY-SENSOR data. Firewalls and other
appliances that fit that description (for example PAN-OS) also land here. Their
sensors are published as `snmp_server_*` metrics.

## Metrics

| Source | Canonical metric |
|--------|------------------|
| entPhySensorType celsius(8) | `snmp_server_thermal_sensor_temperature`, `snmp_server_thermal_sensor_health_info` |
| rpm(10) | `snmp_server_thermal_fan_speed_rpm`, `snmp_server_thermal_fan_health_info` |
| voltsAC(3), voltsDC(4) | `snmp_server_power_voltage_output` |
| watts(6) | `snmp_server_power_sensor_watts` |
| amperes(5) | `snmp_server_power_sensor_amperes` |
| ENTITY-STATE entStateOper on powerSupply(6) entities | `snmp_server_powersupply_health_info` (enabled OK, disabled Critical, testing Warning) |
| ENTITY-MIB chassis entity (class 3) | `snmp_server_system_info`, `snmp_server_chassis_info` |
| ENTITY-MIB powerSupply entities | `snmp_server_powersupply_info` |
| ENTITY-MIB entPhysicalIsFRU true | `snmp_server_component_fru_info` |
| ENTITY-MIB entPhysicalFirmwareRev | `snmp_server_firmware_info` |

Readings are scaled by `entPhySensorPrecision` decimal digits and by the
`entPhySensorScale` SI prefix. The generator turns the prefix into a multiplier
(`entPhySensorScaleFactor`, micro to mega). A reading with another scale or a negative
precision is dropped, so a value is never published in the wrong unit. Sensor names come
from `entPhysicalName`, or from `entPhysicalDescr` when the name is empty. System `model`
falls back to the chassis `entPhysicalDescr` when `entPhysicalModelName` is empty.

Sensor health is `entPhySensorOperStatus` (ok, unavailable, nonoperational). This says
whether the sensor can be read, not whether the value is in range. ENTITY-SENSOR-MIB has no
thresholds.

## Known gaps

- A reading from a sensor in `unavailable` state is still published (typically 0). Its
  health_info says `Unknown`. The engine's `when` takes one condition, and that one is used
  for the sensor type.
- No chassis health rollup.

## Gigabyte, MiTAC and ASUS BMCs

Gigabyte (GBT/MegaRAC), MiTAC (formerly Tyan) and ASUS (ASMB) BMCs publish no
vendor SNMP MIB, so mibpool has no vendor pack for them. Monitor them over **Redfish**,
which all three implement with typed sensors, thresholds and health. If one of these
BMCs exposes ENTITY-SENSOR-MIB, `server_generic` still picks up its temperatures, fans,
voltages and power readings over SNMP.
