# HPE iLO SNMP Inventory — ProLiant DL380 Gen10 BMC

Alternative to Redfish polling for BMC hardware telemetry.

| Field | Value |
| --- | --- |
| Target BMC | `192.0.2.11` |
| SNMP | v2c, community `public` |
| Captured | 2026-07-14 |
| sysDescr | `Integrated Lights-Out 5 3.08 Sep 12 2024` |
| sysName | `ILODUMMY-SN-0146.` |
| sysObjectID | `.1.3.6.1.4.1.232.9.4.11` |
| Enterprise OID | `.1.3.6.1.4.1.232` (CPQ / HPE Insight MIB family) |
| Server | HPE ProLiant DL380 Gen10 |
| Serial | `DUMMY-SN-0146` |
| Product / SKU | `868703-B21` |
| iLO FW | `3.08` (dated `09/12/2024`) |
| System ROM | `U30 v3.30 (07/31/2024)` |
| Total OIDs on full walk | **3974** |

Dell R740 companion inventory: [`docs/dell-idrac-snmp-inventory.md`](dell-idrac-snmp-inventory.md).

```bash
# From a host that can reach the BMC
snmpwalk -v2c -c public -On 192.0.2.11 .1
snmpbulkwalk -v2c -c public -On 192.0.2.11 .1
```

---

## 1. Walk timings

Measured with `snmpwalk` / `snmpbulkwalk` (`-t 10 -r 2 -On -Oe`).

### Overall

| Walk | OID | Time (s) | OID lines |
| --- | --- | ---: | ---: |
| Full tree (`snmpwalk`) | `.1` | **4.71** | 3974 |
| Full tree (`snmpbulkwalk`) | `.1` | **2.40** | 3974 |
| HP/Compaq enterprise only | `.1.3.6.1.4.1.232` | 3.86 | 3968 |
| Redfish-alt combined | multiple | **2.50** | 2170 |
| Live sensors only (health+fans+temps+PSU+power) | multiple | **0.47** | 362 |

Almost the entire agent surface is under enterprise `232` — standard IF/IP/TCP/HOST-RESOURCES/ENTITY MIBs are **empty** on this iLO.

### Category timings (Redfish-relevant)

| Category | OID | Time (s) | Lines | Redfish-ish equivalent |
| --- | --- | ---: | ---: | --- |
| Overall health condition | `.1.3.6.1.4.1.232.6.1` | 0.02 | 3 | `/Systems` health |
| System info (model/serial) | `.1.3.6.1.4.1.232.2` | 0.02 | 22 | `/Systems` identity |
| Equipment / CPUs / ROM | `.1.3.6.1.4.1.232.1` | 0.13 | 99 | Processors + Firmware |
| Health root (`cpqHlth`) | `.1.3.6.1.4.1.232.6` | 1.86–2.11 | 2156 | Chassis + Thermal + Power + log |
| — Fans | `...6.2.6.7` | 0.07 | 60 | Thermal.Fans |
| — Temperatures | `...6.2.6.8` | 0.19 | 259 | Thermal.Temperatures |
| — Power supplies | `...6.2.9` | 0.04 | 38 | Power.PowerSupplies |
| — Power meter | `...6.2.15` | 0.01 | 4 | PowerControl |
| — Memory / ECC | `...6.2.14` | 0.56 | 613 | Memory |
| iLO / Sm2 | `.1.3.6.1.4.1.232.9` | 1.32–1.43 | 1110 | `/Managers` (+ event timestamps) |
| NICs | `.1.3.6.1.4.1.232.18` | 0.21 | 348 | EthernetInterfaces |
| SCSI / logical drive | `.1.3.6.1.4.1.232.3` | 0.03–0.04 | 23 | Volumes (thin) |
| Drive array connectors | `.1.3.6.1.4.1.232.8` | 0.04 | 61 | Storage topology (thin) |
| Firmware inventory | `.1.3.6.1.4.1.232.11` | 0.09–0.13 | 149 | UpdateService / FirmwareInventory |

**Polling recommendation:** live sensors ≈ **0.5s**; avoid walking full `232.6` or `232.9` every cycle (event-log-sized tables dominate). Prefer `snmpbulkwalk` for wide dumps.

---

## 2. Status enum decoding (HPE condition)

Common CPQ condition / present values:

| Value | Typical meaning |
| ---: | --- |
| 1 | other |
| 2 | **ok** / not present (context-dependent for Present) |
| 3 | degraded / **present** (for Present enums) |
| 4 | failed |

**cpqHeMibCondition** on this host: `2` = ok.

Temperature readings are already in **°C** (not tenths). Power meter readings are in **Watts**.

Temperature **locale** enum (column `.3`):

| Value | Locale |
| ---: | --- |
| 3 | system |
| 5 | ioBoard |
| 6 | cpu |
| 7 | memory |
| 10 | powerSupply |
| 11 | ambient |

---

## 3. MIB / OID map — what iLO exposes

| MIB / group | OID prefix | What it provides | Useful for Redfish alt? |
| --- | --- | --- | --- |
| SNMPv2-MIB::system | `.1.3.6.1.2.1.1` | sysDescr/sysName/uptime | Partial |
| IF/IP/TCP/HR/ENTITY | `.1.3.6.1.2.1.*` | empty on this agent | No |
| cpqStdEquipment | `.1.3.6.1.4.1.232.1` | CPU table, System ROM versions | Yes |
| cpqSystemInfo | `.1.3.6.1.4.1.232.2` | Serial, model, product ID | **Yes** |
| cpqScsi | `.1.3.6.1.4.1.232.3` | Logical volume size/status | Partial |
| cpqHlth overall | `.1.3.6.1.4.1.232.6.1` | Global health condition | **Yes** |
| Fans | `.1.3.6.1.4.1.232.6.2.6.7` | Fan present/speed/condition | **Yes** |
| Temperatures | `.1.3.6.1.4.1.232.6.2.6.8` | Temp sensors (°C) | **Yes** |
| Power supplies | `.1.3.6.1.4.1.232.6.2.9` | PSU volts/watts/part/serial | **Yes** |
| Memory modules | `.1.3.6.1.4.1.232.6.2.14` | DIMM inventory + board totals | Yes |
| Power meter | `.1.3.6.1.4.1.232.6.2.15` | Instant / average Watts | **Yes** |
| Health event log-ish | `.1.3.6.1.4.1.232.6.2.11` | Large (~1145 OIDs) event data | Occasional |
| cpqDriveArray | `.1.3.6.1.4.1.232.8` | Array ports / enclosures | Partial |
| cpqSm2 (iLO) | `.1.3.6.1.4.1.232.9` | iLO identity, license, event times | Yes (identity) |
| Firmware inventory | `.1.3.6.1.4.1.232.11` | Component FW name/version/location | Yes |
| cpqNic | `.1.3.6.1.4.1.232.18` | Host NIC name/MAC/location/FW | Yes |

---

## 4. Actual data from this server

### 4.1 Identity & global status

| MIB object | OID | Meaning | Value on server |
| --- | --- | --- | --- |
| sysDescr | `.1.3.6.1.2.1.1.1.0` | Agent description | `Integrated Lights-Out 5 3.08 Sep 12 2024` |
| sysName | `.1.3.6.1.2.1.1.5.0` | SNMP name | `ILODUMMY-SN-0146.` |
| sysUpTime | `.1.3.6.1.2.1.1.3.0` | Agent uptime | ~61d 14h |
| cpqSiServerSystemId / serial | `...232.2.2.2.1.0` | Serial number | `DUMMY-SN-0146` |
| Product ID | `...232.2.2.2.6.0` | SKU | `868703-B21` |
| Model | `...232.2.2.4.2.0` | Product name | `ProLiant DL380 Gen10` |
| cpqHeMibCondition | `...232.6.1.3.0` | Overall health | `2` (**ok**) |
| iLO FW date | `...232.9.2.2.1.0` | FW date | `09/12/2024` |
| iLO FW version | `...232.9.2.2.2.0` | FW version | `3.08` |
| iLO hostname | `...232.9.2.2.15.0` | iLO name | `iLODUMMY-SN-0146` |
| UUID-ish string | `...232.9.2.2.26.0` | Combined ID | `868703DUMMY-SN-0146` |
| System ROM | `...232.1.2.6.1.0` | Active ROM | `U30 v3.30 (07/31/2024)` |
| Redundant ROM | `...232.1.2.6.4.0` | Backup ROM | `U30 v2.90 (07/20/2023)` |

### 4.2 Temperatures (≈ Redfish Thermal.Temperatures)

OID base: `.1.3.6.1.4.1.232.6.2.6.8.1`  
Columns: `.3` locale · `.4` °C · `.5` threshold · `.6` condition  
**37 sensors**, all condition `2` (ok). Highlighted / representative:

| Index | Locale | °C | Threshold °C |
| ---: | --- | ---: | ---: |
| 0.1 | ambient | **23** | 42 |
| 0.15 | ambient | **28** | 70 |
| 0.2 | cpu | **40** | 70 |
| 0.3 | cpu | **40** | 70 |
| 0.96 | cpu | **57** | (none reported) |
| 0.97 | cpu | **50** | (none reported) |
| 0.4 / 0.6 / 0.8 / 0.10 | memory | 32–37 | 90 |
| 0.14 | system (inlet-like) | **24** | 60 |
| 0.12 | system | 35 | 60 |
| 0.23 | system | **70** | 110 |
| 0.25 | system | 64 | 100 |
| 0.28–0.35 | ioBoard | 33–63 | 75–100 |
| 0.54–0.59 | powerSupply | 29–40 | 0–100 |



### 4.3 Fans (≈ Redfish Thermal.Fans)

OID base: `.1.3.6.1.4.1.232.6.2.6.7.1` — **6 fans**.

| Index | Present (`.4`) | Speed (`.5`) | Condition (`.9`) |
| ---: | ---: | ---: | ---: |
| 0.1 | 3 present | 3 | 2 ok |
| 0.2 | 3 present | 3 | 2 ok |
| 0.3 | 3 present | 3 | 2 ok |
| 0.4 | 3 present | 3 | 2 ok |
| 0.5 | 3 present | 3 | 2 ok |
| 0.6 | 3 present | 3 | 2 ok |

Note: this iLO returns a low integer in `cpqHeFltTolFanSpeed` (not a useful RPM). Condition is ok for all; use condition + present for health polling, and Redfish if RPM is required.

### 4.4 Power supplies (≈ Redfish Power.PowerSupplies)

OID base: `.1.3.6.1.4.1.232.6.2.9.3.1`

| Index | Present | Condition | Input V (`.6`) | Output W (`.7`) | Capacity W (`.8`) | Part | Serial | FW (`.14`) |
| ---: | ---: | ---: | ---: | ---: | ---: | --- | --- | --- |
| 0.1 | 3 | 2 ok | **229** | **102** | **800** | 865414-B21 | DUMMY-SN-0147 | 1.00 |
| 0.2 | 3 | 2 ok | **229** | **108** | **800** | 865414-B21 | DUMMY-SN-0148 | 1.00 |

Spare part field `.16` = `866730-001` on both.

### 4.5 Power meter (≈ Redfish PowerControl)

OID base: `.1.3.6.1.4.1.232.6.2.15`

| OID | Meaning | Value |
| --- | --- | ---: |
| `...15.1.0` | Power meter support/status | 2 |
| `...15.2.0` | Reading type / state | 2 |
| `...15.3.0` | **Current power (W)** | **210** |
| `...15.4.0` | **Average power (W)** | **169** |

### 4.6 Processors (≈ Redfish Processors)

OID base: `.1.3.6.1.4.1.232.1.2.2.1.1` (`cpqSeCpuTable`)

| Index | Name (`.3`) | Speed MHz (`.4`) | Max MHz (`.21`) | Status (`.6`) | Threads/cores notes |
| ---: | --- | ---: | ---: | ---: | --- |
| 0 | Intel(R) Xeon(R) Gold 6138 CPU @ 2.00GHz | 2000 | 4000 | 2 ok | family `Xeon`; `.15`=20, `.25`=40 |
| 1 | Intel(R) Xeon(R) Gold 6138 CPU @ 2.00GHz | 2000 | 4000 | 2 ok | same |

(`.15`/` .25` align with 20 cores / 40 threads on Gold 6138.)

### 4.7 Memory (≈ Redfish Memory)

Board summary (`...232.6.2.14.12.1`): 2 boards, each reporting online size `262144` (**256 GB**), speed `2666` MT/s.

Module table (`...232.6.2.14.13.1`): **24 slots**, **16 populated**.

| Location | Size | Speed MT/s | Manufacturer | Part |
| --- | --- | ---: | --- | --- |
| PROC 1 DIMM 3–10 (8 modules) | 32 GB each | 2666 | HPE | 840758-091 |
| PROC 2 DIMM 3–10 (8 modules) | 32 GB each | 2666 | HPE | 840758-091 |
| PROC 1/2 DIMM 1,2,11,12 | empty | — | — | — |

**Total populated memory: 512 GB.**

Scalars of interest: `...14.3.0` = 16 (populated module count), `...14.6.0` = 2666 (speed), `...14.8.0` = 524288 (aggregate size field → **512 GB**).

### 4.8 Host NICs (≈ Redfish EthernetInterfaces)

OID base: `.1.3.6.1.4.1.232.18.2.3.1.1` — **8 ports**.

| Idx | Location (`.31`) | Model (`.39`) | MAC (`.4`) | FW (`.41`) | PCI (`.43`) |
| ---: | --- | --- | --- | --- | --- |
| 1 | Embedded ALOM | HPE Eth 10/25Gb 2p 640FLR-SFP28 Adptr | 02:00:00:00:01:01 | 14.32.1010 | 0000:5d:00.0 |
| 2 | Embedded ALOM | HPE Eth 10/25Gb 2p 640FLR-SFP28 Adptr | 02:00:00:00:01:02 | 14.32.1010 | 0000:5d:00.0 |
| 3 | Embedded LOM | HPE Ethernet 1Gb 4-port 331i Adapter - NIC | 02:00:00:00:01:03 | 20.30.41 | 0000:02:00.0 |
| 4 | Embedded LOM | HPE Ethernet 1Gb 4-port 331i Adapter - NIC | 02:00:00:00:01:04 | 20.30.41 | 0000:02:00.0 |
| 5 | Embedded LOM | HPE Ethernet 1Gb 4-port 331i Adapter - NIC | 02:00:00:00:01:05 | 20.30.41 | 0000:02:00.0 |
| 6 | Embedded LOM | HPE Ethernet 1Gb 4-port 331i Adapter - NIC | 02:00:00:00:01:06 | 20.30.41 | 0000:02:00.0 |
| 7 | PCI-E Slot 1 | HPE Eth 10Gb 2p 562T Adptr | 02:00:00:00:01:07 | 10.55.3 | 0000:12:00.0 |
| 8 | PCI-E Slot 1 | HPE Eth 10Gb 2p 562T Adptr | 02:00:00:00:01:08 | 10.55.3 | (end of view) |

### 4.9 Storage (≈ Redfish Storage) — thinner than Dell

**Controller firmware inventory** lists `HPE Smart Array P408i-a SR Gen10` at FW `1.04`.

**Logical drive** (`cpqScsi` `...232.3.2.2.2.1`): one volume, size `2097152` (**~2 TB** if MB), status fields ok-ish (`4`/`2` pattern). Model string blank.

**Drive array** (`...232.8.2.1.1`): two connector entries on Slot 0 — `Port 1I Box 3` and `Port 2I Box 0`. Physical disk model/serial/capacity are **not** richly populated on this SNMP view (unlike Dell iDRAC).

### 4.10 Firmware inventory (≈ Redfish FirmwareInventory)

OID base: `.1.3.6.1.4.1.232.11.2.14.1.1`

| Component (`.4`) | Version (`.5`) | Location (`.6`) |
| --- | --- | --- |
| iLO | 3.08 Sep 12 2024 | System Board |
| System ROM | U30 v3.30 (07/31/2024) | System Board |
| Redundant System ROM | U30 v2.90 (07/20/2023) | System Board |
| Intelligent Platform Abstraction Data | 16.5.0 Build 53 | System Board |
| Power Management Controller Firmware | 1.1.4 | System Board |
| Power Management Controller FW Bootloader | 1.1 | System Board |
| System Programmable Logic Device | 0x2A | System Board |
| Server Platform Services (SPS) Firmware | 4.1.5.2 | System Board |
| HPE Smart Storage Energy Pack 1 Firmware | 0.60 | Energy Pack 1 |
| Innovation Engine (IE) Firmware | 0.2.3.0 | System Board |
| Embedded Video Controller | 2.5 | System Board |
| HPE Smart Array P408i-a SR Gen10 | 1.04 | Embedded |
| HPE Eth 10/25Gb 2p 640FLR-SFP28 Adptr | 14.32.1010 | Embedded |
| HPE Ethernet 1Gb 4-port 331i Adapter - NIC | 20.30.41 | Embedded |
| HPE Eth 10Gb 2p 562T Adptr | 10.55.3 | Slot 1 |

---

## 5. Suggested SNMP polling profile (Redfish substitute)

Minimal periodic set (health + live sensors):

```text
.1.3.6.1.4.1.232.6.1                # overall health                 ~0.02s
.1.3.6.1.4.1.232.6.2.6.7            # fans                           ~0.07s
.1.3.6.1.4.1.232.6.2.6.8            # temperatures                   ~0.19s
.1.3.6.1.4.1.232.6.2.9.3            # PSU table                      ~0.04s
.1.3.6.1.4.1.232.6.2.15             # power meter (W)                ~0.01s
```

**Expected wall time ≈ 0.5 s** (matches timed `live_sensors` walk).

Inventory / slower cadence:

```text
.1.3.6.1.4.1.232.2                  # model / serial
.1.3.6.1.4.1.232.1                  # CPUs / ROM
.1.3.6.1.4.1.232.6.2.14             # memory modules
.1.3.6.1.4.1.232.18                 # NICs
.1.3.6.1.4.1.232.11                 # firmware inventory
.1.3.6.1.4.1.232.9.2.2              # iLO identity (skip 9.2.3 event flood)
.1.3.6.1.4.1.232.3 / .232.8         # storage (limited detail)
```

### Redfish coverage vs gaps

| Redfish area | SNMP coverage on this iLO |
| --- | --- |
| System health / identity | Strong |
| Thermal (temps) | Strong (°C) |
| Fans | Presence/health yes; **RPM weak** on this agent |
| Power (PSU + Watts) | Strong |
| Processors / Memory | Strong |
| Host NICs (identity/MAC/FW) | Strong |
| Firmware inventory | Strong |
| Storage (PD model/serial/RAID detail) | **Weak** vs Dell iDRAC SNMP |
| IF-MIB host counters | Not exposed |
| Accounts, virtual media, FW update actions | Not via these GET tables |

---

## 6. References

MIB reference: HPE **CPQHLTH-MIB**, **CPQSTDEQ-MIB**, **CPQSINFO-MIB**, **CPQSM2-MIB**, **CPQNIC-MIB**, **CPQHOST-MIB** under enterprise `232`.
