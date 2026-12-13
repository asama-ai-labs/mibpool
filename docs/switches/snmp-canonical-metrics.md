# Switch SNMP canonical metrics (`snmp_switch_*`)

Clients query **one stable switch schema** regardless of vendor (Dell OS10 today; Arista stub). Metric names use the class prefix:

```text
snmp_switch_<rest>
```

Authoritative list: [`deploy/normalize/classes/switch/metrics.yaml`](../../deploy/normalize/classes/switch/metrics.yaml).

Server / PDU contracts: [servers/snmp-canonical-metrics.md](../servers/snmp-canonical-metrics.md).

---

## Contract

### Identity / hardware

| Metric | Kind | Labels | Source (Dell OS10) |
|--------|------|--------|--------------------|
| `snmp_switch_system_info` | info | `manufacturer`, `model`, `serial_number`, `hostname`, `firmware_version`, `location`, `contact`, … | `sysName` / Location / Contact + parsed `sysDescr` + chassis |
| `snmp_switch_chassis_info` | info | `id`, `name`, `model`, `serial_number`, `service_tag`, `mac_address`, `ppid`, `hw_rev`, `firmware_version`, … | ENTITY class chassis + `os10Chassis*` |
| `snmp_switch_chassis_temp_celsius` | gauge | `id` | `os10ChassisTemp` |
| `snmp_switch_psu_info` / `snmp_switch_psu_health_info` | info | `id`, `name`, `descr`, `type`, `ppid`, `serial_number`, `hw_rev`, … | `os10PowerSupply*` + ENTITY (PPID↔serial) |
| `snmp_switch_fan_info` / `snmp_switch_fan_tray_info` / health | info | `id`, `hw_rev`, … | `os10Fan*` / `os10FanTray*` + ENTITY |
| `snmp_switch_card_info` / `snmp_switch_card_health_info` / `snmp_switch_card_temp_celsius` | info/gauge | `id`, `chassis_id`, `name`, `type`, `hw_rev`, … | `os10Card*` + ENTITY module |
| `snmp_switch_transceiver_info` | info | `if_index`, `name`, `manufacturer`, `capacity`, … | ENTITY port rows with optic vendor (e.g. Mellanox, FINISAR) |

### Interfaces

| Metric | Kind | Labels | Source |
|--------|------|--------|--------|
| `snmp_switch_ethernet_info` | info | `if_index`, `name`, `descr`, `alias`, `mac_address`, `speed_mbps`, `capacity`, `card_id` | Physical ethernet (ENTITY → OS10 card) |
| `snmp_switch_portchannel_info` | info | `if_index`, `name`, `descr`, `alias`, `mac_address`, `speed_mbps` | Port-channel / LAG interface |
| `snmp_switch_vlan_info` | info | `if_index`, `name`, `descr`, `alias`, `speed_mbps` | VLAN interface |
| `snmp_switch_if_oper_status` / `snmp_switch_if_admin_status` | info | `if_index`, `status` | `ifOperStatus` / `ifAdminStatus` |
| `snmp_switch_if_{in,out}_{octets,errors,discards}` | counter | `if_index` | IF / ifX |
| `snmp_switch_if_fcs_errors` / `snmp_switch_if_alignment_errors` | counter | `if_index` | EtherLike `dot3Stats*` |

### Host resources

| Metric | Kind | Labels | Source |
|--------|------|--------|--------|
| `snmp_switch_cpu_load` | gauge | `id` | `hrProcessorLoad` |
| `snmp_switch_loadavg` | gauge | `id`, `period` (`1m`/`5m`/`15m`) | `laLoadFloat` |
| `snmp_switch_processor_info` | info | `id`, `name`, `type` | `hrDevice*` (processors) |
| `snmp_switch_memory_info` | info | `id`, `name`, `type`, `size_bytes` | Physical RAM only |
| `snmp_switch_storage_info` | info | `id`, `name`, `type`, `size_bytes` | All `hrStorage*` plus physical disks (size as label) |
| `snmp_switch_disk_info` | info | `id`, `name`, `type`, `size_bytes` | Physical disk (`hrDiskStorage`) |
| `snmp_switch_storage_used_bytes` | gauge | `id` | Telemetry (`hrStorageUsed` × units) |

### Topology

| Metric | Kind | Labels | Source |
|--------|------|--------|--------|
| `snmp_switch_lldp_neighbor_info` | info | `local_port`, `local_port_id`, `remote_*` | `lldpRem*` + `lldpLocPortId` |
| `snmp_switch_lag_info` | info | `if_index`, `lag_if_index`, `actor_oper_key`, `attached_agg_id` | Member→Po join (`oper_key`↔`admin_key`); skipped when not in a lag |
| `snmp_switch_fdb_entry_info` | info | `vlan`, `mac_address`, `port`, `status` | Q-BRIDGE `dot1qTpFdb*` |

Shared / class enums: [`deploy/normalize/enums.yaml`](../../deploy/normalize/enums.yaml), [`classes/switch/enums.yaml`](../../deploy/normalize/classes/switch/enums.yaml).

---

## HTTP

```
GET /snmp?target=<switch-ip>&module=telemetry|inventory&auth=<v2c|public_v2>
```

- `normalize=false` — raw MIB names.
- `vendor=dell_os10` — override discovery.

---

## Example PromQL

```promql
snmp_switch_if_oper_status{hostname="switch-lab-1", status="up"}
snmp_switch_psu_health_info{hostname="switch-lab-1"}
snmp_switch_lldp_neighbor_info{hostname="switch-lab-1"}
snmp_switch_fdb_entry_info{hostname="switch-lab-1", vlan="3390"}
snmp_switch_cpu_load{hostname="switch-lab-1"}
```
