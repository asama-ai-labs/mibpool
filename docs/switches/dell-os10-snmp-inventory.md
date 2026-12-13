# Dell OS10 SNMP Inventory — S4148T-ON

Live audit of SNMP MIB coverage for Dell EMC Networking OS10 (inventory / telemetry / topology).

| Field | Value |
| --- | --- |
| Target switch | `192.0.2.20` (`switch-lab-1`) |
| SNMP | v2c (snmp_exporter auth `public_v2`) |
| Captured | 2026-07-17 |
| sysName | `switch-lab-1` |
| sysObjectID | `.1.3.6.1.4.1.674.11000.5000.100.2.1.8` (PRODUCTS identity; **chassis objects are under `.4`**) |
| Platform | Dell EMC Networking **S4148T-ON**, OS10 Enterprise **10.5.4.4** |
| Service tag | `DUMMY-TAG-0005` |
| Peer | `switch-lab-2` (`192.0.2.21`, serial `DUMMY-TAG-0006`) |

OS10 MIB sources: [docs/MIBS.md](../MIBS.md).

```bash
# From a host that can reach the BMC
snmpbulkwalk -v2c -c public -On -Oe 192.0.2.20 1.3.6.1.4.1.674.11000
```

Fixture refresh (normalized `snmp_switch_*`):

```bash
./scripts/scrape-fixtures.sh <targets-file>   # see docs/FIXTURES.md
# → fixtures/testdata/switch/dell-os10-s4148t-on/{inventory,telemetry}.{raw.,}prom
```

---

## 1. Walk timings

Measured with `snmpbulkwalk` (`-t 5 -r 1 -On -Oe`).

### Standards MIBs (Dell OS10 supported list)

| Module | OID | Time (s) | OID lines | On agent? | In scrape / generator? |
| --- | --- | ---: | ---: | --- | --- |
| SNMPv2-MIB | `.1.3.6.1.2.1.1` | 0.07 | 39 | Yes | **Yes** (inventory) |
| IF-MIB | `.1.3.6.1.2.1.2` | 3.25 | 1909 | Yes | **Partial** (selected columns) |
| IF-MIB ifXTable | `.1.3.6.1.2.1.31` | 3.54 | 2014 | Yes | **Partial** (HC counters + name/alias/speed) |
| IP-MIB | `.1.3.6.1.2.1.4` | **32.83** | **14292** | Yes | **Out of scope** (full table too large; ARP not canonical) |
| IP-FORWARD-MIB | `.1.3.6.1.2.1.4.24` | ~1 | 313 | Yes | No (optional later) |
| TCP-MIB | `.1.3.6.1.2.1.6` | 1.86 | 1009 | Yes | No |
| UDP-MIB | `.1.3.6.1.2.1.7` | 0.16 | 24 | Yes | No |
| EtherLike-MIB | `.1.3.6.1.2.1.10.7` | 5.34 | 2544 | Yes | **Partial** (selected `dot3Stats*` in telemetry generator) |
| HOST-RESOURCES-MIB | `.1.3.6.1.2.1.25` | **41.33** | 6397 | Yes | **Partial** (CPU/storage columns) |
| ENTITY-MIB | `.1.3.6.1.2.1.47` | 1.57 | 1170 | Yes | **Yes** (entPhysicalTable columns) |
| BRIDGE-MIB / Q-BRIDGE | `.1.3.6.1.2.1.17` | 2.83 | 1590 | Yes | **Partial** (base + FDB in inventory generator) |
| OSPF-MIB | `.1.3.6.1.2.1.14` | 0.16 | 0* | **No** | Out of scope |
| OSPFV3-MIB | `.1.3.6.1.2.1.191` | 0.21 | 0* | **No** | Out of scope |
| LLDP-MIB (+ EXT) | `.1.0.8802.1.1.2` | 1.82 | 1496 | Yes | **Partial** (loc port + rem identity) |
| IEEE8023-LAG-MIB | `.1.2.840.10006.300.43` | 5.83 | 4320 | Yes | **Partial** (keys + attachment) |
| IEEE8021-PFC-MIB | `.1.3.111.2.802.1.1.13` | 0.14 | 0* | **No** | Out of scope |
| SFLOW-MIB | `.1.3.6.1.4.1.14706` | 0.06 | 0* | **No** | Out of scope |
| SNMP-* framework/user/vacm | various | — | — | Present | Out of scope (agent mgmt) |

\* Walk returned “No Such Object” (counted as 1 error line in the dump).

### Dell enterprise MIBs

| Module | OID | Time (s) | Lines | On agent? | In scrape? |
| --- | --- | ---: | ---: | --- | --- |
| DELLEMC-OS10-SMI / PRODUCTS | `.…11000.5000.100.1` / `.2` | ~0.1 | **0 walkable** | Identity only via `sysObjectID` | Discovery only |
| **DELLEMC-OS10-CHASSIS** | `.…11000.5000.100.4` | 0.87 | **133** | **Yes** | **Yes** |
| Enterprise `.5` (likely PORT-SECURITY table) | `.…11000.5000.100.5` | ~2 (in full enterprise walk) | **1372** | Yes | No (deferred) |
| DELLEMC-OS10-BGP4V2 | `os10Experiment 1` (`.…11000.5000.200.1`) | — | — | MIB present; not in this `.100` walk | Out of scope |
| DELLEMC-OS10-TC | textual conventions | — | — | N/A (types) | N/A |

MIB sources: SMI, TC, PRODUCTS, CHASSIS, BGP4V2, PORT-SECURITY, fetched by `deploy/scripts/download_mibs.sh` (see [docs/MIBS.md](../MIBS.md)).

**Important:** Chassis FRU / temp / PSU / fan objects live under **`.4`** (`os10ChassisMib ::= { os10 4 }`). Walking `.100.2` returns *No Such Object* even though `sysObjectID` points at `.2.1.8`.

### Polling recommendation

| Job | Target duration | Walk set |
| --- | --- | --- |
| Telemetry (~30s) | ~5–15 s | IF counters + EtherLike FCS/align + OS10 chassis health + HOST load + LAG attach |
| Inventory (~15m) | ~10–30 s | system + IF inventory + ENTITY + OS10 chassis + LLDP remotes + LAG keys + Q-BRIDGE FDB |
| Avoid | — | Full IP-MIB (33s / 14k), full HOST-RESOURCES tree (41s), BGP `.5` unless routing alerts need it |

---

## 2. Status / enum notes (OS10)

| Object | Values observed | Canonical map (`classes/switch/enums.yaml`) |
| --- | --- | --- |
| `os10PowerSupplyOperStatus` / `os10FanOperStatus` / `os10FanTrayOperStatus` / `os10CardStatus` | `1` = up/OK | → `health=OK` |
| `ifOperStatus` / `ifAdminStatus` | `1` up, `2` down, … | → `status=up\|down\|…` |

---

## 3. MIB map — relevance for normalize

| MIB / group | What it provides | Useful for | Status |
| --- | --- | --- | --- |
| SNMPv2 system | Hostname, uptime, OS string | Identity | Covered → `snmp_switch_system_info` |
| IF-MIB / ifX | Port inventory + HC counters + errors | Telemetry | Covered → `snmp_switch_if_*` |
| EtherLike `dot3Stats*` | Media errors | Telemetry | Covered → `snmp_switch_if_fcs_errors`, `snmp_switch_if_alignment_errors` |
| ENTITY-MIB | FRU tree (chassis, ports, revs, serials) | Inventory | Covered → merged into `chassis` / `psu` / `fan_tray` / `card` / `ethernet_info` / `transceiver_info` |
| HOST-RESOURCES | CPU load, filesystem | Telemetry | Covered → `snmp_switch_cpu_load`, `snmp_switch_storage_*` |
| UCD `laLoadFloat` | Load average | Telemetry | Covered → `snmp_switch_loadavg` |
| LLDP | Neighbors | Topology | Covered → `snmp_switch_lldp_*` |
| IEEE8023-LAG | Port-channels | Topology | Covered → `snmp_switch_lag_*` |
| Q-BRIDGE FDB | MAC→port (VLAN) | Topology | Covered → `snmp_switch_fdb_entry_info` |
| IP ARP | MAC↔IP on VLAN/SVI | Topology | Out of scope (not useful as inventory/telemetry) |
| OS10 chassis `.4` | Service tag, PPID, temp, PSU/fan/card | Inventory + health | Covered → `snmp_switch_*` |
| OS10 enterprise `.5` | PORT-SECURITY table (~91×15 cols) | Security | Out of scope for v1 |
| TCP/UDP / full IP | Stack tables | Low value | Out of scope |
| OSPF / SFLOW / PFC | — | — | Absent on this agent |
| DELLEMC-OS10-BGP4V2 | BGP (`os10Experiment`) | Routing | Out of scope for v1 |

---

## 4. OS10 chassis objects (live)

Under `.1.3.6.1.4.1.674.11000.5000.100.4.1` on switch-lab-1:

| Area | Examples | Notes |
| --- | --- | --- |
| Chassis | product base/PN/SN, service tag `DUMMY-TAG-0005`, MAC, PPID, temp | → `snmp_switch_chassis_*` / `system_info` |
| Card | S4148T-ON interface module descr, PPID, status, temp | → `snmp_switch_card_*` |
| PSU | 2× PPID / service tag / oper status | → `snmp_switch_psu_*` |
| Fan tray / fan | 4 trays, 10 fans, oper status | → `snmp_switch_fan_*` |

ENTITY-MIB classes on this device: port(10)×54, module(9)×7, powerSupply(6)×2, chassis(3)×1, stack(11)×1.

---

## 5. Current scrape vs repo generator

| Source | Modules | Notes |
| --- | --- | --- |
| Plain snmp_exporter | `dell_s4148` on `:9117` / `:9118` | Selective IF / ENTITY / HOST / LLDP / LAG / OS10 `.4` — feeds VictoriaMetrics today |
| Repo generator | [`switch_dell_os10.yml`](../../deploy/generators/switch_dell_os10.yml) | Same core + EtherLike subset + BRIDGE FDB; modules `switch_dell_os10_{telemetry,inventory}` |
| Normalize packs | [`classes/switch/vendors/dell_os10/`](../../deploy/normalize/classes/switch/vendors/dell_os10/) | Maps to `snmp_switch_*` |
| Fixtures | [`fixtures/testdata/switch/dell-os10-s4148t-on/`](../../fixtures/testdata/switch/dell-os10-s4148t-on/) | Refreshed 2026-07-17 |

`./deploy/regenerate.sh` writes `deploy/generated/switch_dell_os10.yml` and merges its modules into `deploy/snmp_*.yml` (needs the OS10 MIBs from `download_mibs.sh` + generator image).

---

## 6. Gaps / follow-ups

1. Regenerate and deploy `switch_dell_os10_*` (adds EtherLike + Q-BRIDGE FDB; **`ifPhysAddress` must use `type: PhysAddress48`**, not `DisplayString` — the live `dell_s4148` module currently mangles MACs to UTF-8 replacement garbage).
2. Optional: PORT-SECURITY / BGP modules for security/routing alerts.
3. Arista pack — standard MIBs only until a live device exists.
