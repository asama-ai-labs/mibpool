# Storage arrays: canonical SNMP metrics

The `storage` class covers NAS clusters and block arrays. Canonical names are defined in
[`deploy/normalize/classes/storage/metrics.yaml`](../../deploy/normalize/classes/storage/metrics.yaml);
vendor packs live under `deploy/normalize/classes/storage/vendors/`.

| Pack | MIB | Detection | Status |
|------|-----|-----------|--------|
| `netapp` | NETAPP-MIB | sysObjectID `1.3.6.1.4.1.789`, requires `789.1.1` (product group) | Written from the MIB; checked with synthetic walks |
| `powerscale` | ISILON-MIB | sysObjectID `1.3.6.1.4.1.12124` or `1.3.6.1.4.1.12325.1.1.2.1.1` (bsnmpd, OneFS 8+), fallback 5, requires `12124` | Written from the MIB; checked with synthetic walks |
| `ddn_sfa` | SFA-INFO | sysObjectID `1.3.6.1.4.1.6894`, fallback 6 (controllers report net-snmp Linux `8072.3.2.10`), requires `6894.2` | Written from the MIB; checked with synthetic walks |

NetApp E-Series (SANtricity, sysObjectID `789.1123`) does not implement NETAPP-MIB's filer
tables and is not handled by `netapp`: the `requires_oid` gate rejects it.

## Conventions

- `health` is normalized to `OK`, `Warning`, `Critical`, `Unknown`. `state` keeps the
  vendor's own state word.
- `id` is the vendor's stable key for a row; info, health and reading metrics of the same
  object share it. `node_id` is the node name where the row belongs to one node.
- Pools, aggregates, volumes and filesystems share one family (`snmp_storage_pool_*`) with a
  `type` label: `aggregate`, `volume`, `filesystem` or `pool`. A pool's key is `(type, svm, id)`.
- All capacities are bytes. KB columns are multiplied by 1024; 64-bit columns are used
  where the MIB has them (NetApp `df64*KBytes`, OneFS `ifs*Bytes`, `diskSizeBytes`).

## Metrics

| Metric | Kind | Labels | NetApp ONTAP 9 | PowerScale OneFS | DDN SFA |
|--------|------|--------|----------------|------------------|---------|
| `snmp_storage_system_info` | info | manufacturer, model, serial_number, firmware_version, hostname, location, contact, cluster_name, cluster_id | productModel, productVersion (release extracted), clusterIdentitySerialNumber (else productSerialNum), clusterIdentityName/Uuid, sysName | sysDescr (`OneFS v…`), clusterName, clusterGUID, sysName | systemName as cluster_name, sysName |
| `snmp_storage_system_health_info` | info | health | miscGlobalStatus | clusterHealth | — |
| `snmp_storage_node_info` | info | id, name, manufacturer, model, serial_number, firmware_version, location, type | nodeTable (nodeModel, nodeSerialNumber, nodeVendor, nodeProductVersion) | nodeName, nodeType, chassisModel, chassisSerialNumber (answering node) | — |
| `snmp_storage_node_health_info` | info | id, health | cDOTMiscGlobalStatus | nodeHealth | — |
| `snmp_storage_node_cluster_connected` | gauge | id | nodeHealth (Boolean) | — | — |
| `snmp_storage_node_uptime_seconds` | gauge | id | nodeUptime / 100 | — | — |
| `snmp_storage_node_over_temperature` | gauge | id | nodeEnvOverTemperature (no=0, yes=1) | — | — |
| `snmp_storage_node_failed_fans` | gauge | id | nodeEnvFailedFanCount | — | — |
| `snmp_storage_node_failed_psus` | gauge | id | nodeEnvFailedPowerSupplyCount | — | — |
| `snmp_storage_battery_health_info` | info | node_id, health, state | nodeNvramBatteryStatus | — | — |
| `snmp_storage_enclosure_info` | info | id, name, node_id, manufacturer, model, serial_number, hw_rev, disk_bays | enclTable | — | — |
| `snmp_storage_enclosure_health_info` | info | id, name, health, state | enclContactState | — | — |
| `snmp_storage_disk_info` | info | id, name, node_id, enclosure_id, bay, pool_id, model, serial_number, firmware_version, wwn | — (see gaps) | diskTable (EMPTY bays skipped) | physicalDiskTable |
| `snmp_storage_disk_capacity_bytes` | gauge | id, node_id | — | diskSizeBytes | — |
| `snmp_storage_disk_health_info` | info | id, node_id, health, state | — | diskStatus (text) | physDiskState |
| `snmp_storage_disks` | gauge | state | diskSummary (total, active, spare, failed, prefailed, reconstructing) | — | — |
| `snmp_storage_pool_info` | info | id, name, type, svm, node_id, parent, raid_type, usage | aggrTable (raid type, owner), volTable (svm, aggregate) | — | poolTable (poolType as usage) |
| `snmp_storage_pool_health_info` | info | id, name, type, svm, health, state, status | aggrState/aggrStatus, volState/volStatus | — | — |
| `snmp_storage_pool_capacity_bytes` | gauge | id, name, type, svm | df64TotalKBytes × 1024 | ifsTotalBytes | — |
| `snmp_storage_pool_used_bytes` | gauge | id, name, type, svm | df64UsedKBytes × 1024 | ifsUsedBytes | — |
| `snmp_storage_pool_available_bytes` | gauge | id, name, type, svm | df64AvailKBytes × 1024 | ifsAvailableBytes | — |
| `snmp_storage_pool_disks` | gauge | id, name, type | — | — | poolNumDisks |
| `snmp_storage_fan_speed_rpm` | gauge | id, name, node_id | — | fanSpeed | — |
| `snmp_storage_fan_health_info` | info | id, name, node_id, enclosure_id, position, health | — | — | fanStatus |
| `snmp_storage_psu_health_info` | info | id, name, node_id, enclosure_id, position, health | — | — | powerStatus |
| `snmp_storage_temperature_celsius` | gauge | id, name, node_id | — | tempSensorValue (string) | — |
| `snmp_storage_temperature_health_info` | info | id, name, node_id, enclosure_id, position, health | — | — | tempStatus |
| `snmp_storage_read_bytes_total` | counter | layer | misc64DiskReadBytes (layer=disk) | clusterIfsOutBytes (layer=filesystem) | — |
| `snmp_storage_write_bytes_total` | counter | layer | misc64DiskWriteBytes (layer=disk) | clusterIfsInBytes (layer=filesystem) | — |

Throughput is not common to all three: SFA-INFO has none, and NetApp counts drive I/O
while OneFS counts client bytes into and out of `/ifs`. The `layer` label keeps the two
apart; do not compare them across vendors. IOPS is not mapped.

## Health mappings

| Vendor value | health |
|--------------|--------|
| NetApp miscGlobalStatus / cDOTMiscGlobalStatus: ok(3) | OK |
| nonCritical(4) | Warning |
| critical(5), nonRecoverable(6) | Critical |
| other(1), unknown(2) | Unknown |
| NetApp aggrState / volState: online | OK |
| restricted, creating, mounting, unmounting, destroying | Warning |
| offline, failed, partial | Critical |
| NetApp nodeNvramBatteryStatus: ok, fullyCharged | OK |
| partiallyDischarged, nearEndOfLife, overCharged | Warning |
| fullyDischarged, notPresent, atEndOfLife | Critical |
| NetApp enclContactState: active | OK; initializing, transitioning, reconfiguring Warning; inactive Critical; nonexistent Unknown |
| OneFS clusterHealth / nodeHealth: ok(0) OK, attn(1) Warning, down(2) Critical, invalid(3) Unknown | |
| OneFS diskStatus: HEALTHY, L3, JOURNAL, BOOT_DRIVE, NEW, USED | OK |
| SMARTFAIL, PREPARING, ERASE, NOT_IN_USE, INSECURE, UNENCRYPTED | Warning |
| DEAD, REPLACE, STALLED, WRONG_TYPE | Critical |
| DDN tempStatus: normal(1) OK, warning(2) Warning, critical(3) Critical | |
| DDN fanStatus / powerStatus: healthy(1) OK, failure(2) Critical | |
| DDN physDiskState: normal(1) OK, failed(2) Critical, predictedfailure(3) Warning, unknown(4) Unknown | |

A OneFS disk state not in the table passes through unchanged as `health`.

## Known gaps

- **NetApp per-disk inventory.** ONTAP 9 does not fill the 7-Mode RAID tables (raidPTable,
  spareTable, otherDiskTable), so disks are counted through `diskSummary` only.
- **NetApp shelf sensors.** enclTable reports PSUs, fans and temperatures as comma-separated
  lists in one string per shelf (`enclFansFailed`, `enclTempSensorsCurrentTemp`). Splitting
  them needs an engine feature (a list split into rows); only shelf identity and contact
  state are mapped. Node-level failed fan / PSU counts and the over-temperature flag stand in.
- **NetApp RAID degradation.** `aggrStatus` text such as `raid_dp, aggr, degraded` is kept in
  the `status` label, but `health` follows `aggrState` (online). Raising health on a
  substring needs a `when` "not contains" condition the engine lacks.
- **OneFS** has no PSU or fan status objects. `powerSensorTable` mixes volts and amps in one
  string column without a unit field, so it is not mapped. Node data is for the node whose
  agent answers.
- **DDN SFA-INFO** has no controllers, virtual disks, capacities, readings, model, serial or
  firmware objects. Pools carry only id, role and disk count.
