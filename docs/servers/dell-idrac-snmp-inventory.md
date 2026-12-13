# Dell iDRAC SNMP Inventory — PowerEdge R740 BMC

Alternative to Redfish polling for BMC hardware telemetry.

| Field | Value |
| --- | --- |
| Target BMC | `192.0.2.10` |
| SNMP | v2c, community `public` |
| Captured | 2026-07-14 |
| sysName | `DUMMY-HOST-0012` |
| Enterprise OID | `.1.3.6.1.4.1.674.10892.5` (IDRAC-MIB-SMIv2) |
| BMC product | iDRAC9 `7.00.00.183` |
| Server | Dell PowerEdge R740, Service Tag `DUMMY-TAG-0002` |
| Host name (OS) | `host-lab` |
| Total OIDs on full walk | **3306** |

```bash
# From a host that can reach the BMC
snmpwalk -v2c -c public -On 192.0.2.10 .1
# Faster equivalent
snmpbulkwalk -v2c -c public -On 192.0.2.10 .1
```

---

## 1. Walk timings

Measured with `snmpwalk` / `snmpbulkwalk` (`-t 10 -r 2 -On -Oe`).

### Overall

| Walk | OID | Time (s) | OID lines |
| --- | --- | ---: | ---: |
| Full tree (`snmpwalk`) | `.1` | **6.93** | 3306 |
| Full tree (`snmpbulkwalk`) | `.1` | **4.72** | 3306 |
| Dell iDRAC MIB only | `.1.3.6.1.4.1.674.10892.5` | 6.87 | 1741 |
| Redfish-alt combined (info+status+power+thermal+CPU+mem+NIC+storage) | multiple | **3.18** | 1269 |

### Category timings (Redfish-relevant)

| Category | OID | Time (s) | Lines | Redfish-ish equivalent |
| --- | --- | ---: | ---: | --- |
| Global status | `.1.3.6.1.4.1.674.10892.5.2` | 0.03 | 5 | `/Systems` health + power state |
| Inventory / identity | `.1.3.6.1.4.1.674.10892.5.1` | 0.55 | 29 | `/Systems`, `/Managers` |
| Power group | `.1.3.6.1.4.1.674.10892.5.4.600` | 0.85 | 466 | `/Chassis/.../Power` |
| — PSU table | `...4.600.12` | 0.05 | 30 | PowerSupplies |
| — Voltage probes | `...4.600.20` | 0.71 | 378 | Voltages |
| — Amperage / power consumption | `...4.600.30` | 0.05 | 29 | PowerControl / Amperage |
| Thermal group | `.1.3.6.1.4.1.674.10892.5.4.700` | 0.31 | 140 | `/Chassis/.../Thermal` |
| — Fans | `...4.700.12` | 0.13 | 84 | Fans |
| — Temperatures | `...4.700.20` | 0.08 | 48 | Temperatures |
| CPUs | `...4.1100.30` | 0.08 | 44 | `/Systems/.../Processors` |
| Memory | `...4.1100.50` | 0.57 | 160 | `/Systems/.../Memory` |
| NICs | `...4.1100.90` | 0.18 | 88 | EthernetInterfaces |
| Storage (PD + VD + controller) | `...5.5.1.20` | 0.62 | 337 | `/Systems/.../Storage` |
| — Physical disks | `...20.130` | 0.56 | 337 | Drives |
| — Virtual disks | `...20.140` | 0.08 | 44 | Volumes |

### Other trees present

| Category | OID | Time (s) | Lines | Notes |
| --- | --- | ---: | ---: | --- |
| SNMPv2 system | `.1.3.6.1.2.1.1` | 0.04 | 31 | sysName, uptime, enterprise |
| IF-MIB | `.1.3.6.1.2.1.2` | 0.38 | 221 | **iDRAC** NICs only (`lo`, `eth0`, `bond0`, …) |
| IP-MIB | `.1.3.6.1.2.1.4` | 1.55 | 758 | BMC networking |
| TCP / UDP / ICMP / snmp | various | ~0.6 | ~257 | BMC stack stats |
| HOST-RESOURCES / ENTITY | `.1.3.6.1.2.1.25` / `.47` | ~0 | empty | Not implemented on this BMC |
| Chassis / system state | `...4.200`, `...4.300` | ~0.2 | ~120 | Aggregated health / chassis info |
| Intrusion / batteries / SD (1100 area) | `...4.1100` | ~1.0 | 477 | Broader device inventory |

**Polling recommendation for Redfish replacement:** walk only the Redfish-alt OID set (~3.2s) or use targeted `snmpget`/`snmpbulkwalk` of status + thermal + power consumption (~0.2–0.4s). Avoid full `.1` walks in a tight loop; use `snmpbulkwalk` when a wide dump is needed.

---

## 2. Status enum decoding (Dell ObjectStatusEnum)

| Value | Meaning |
| ---: | --- |
| 1 | other |
| 2 | unknown |
| 3 | **ok** |
| 4 | nonCritical |
| 5 | critical |
| 6 | nonRecoverable |

**PowerStateStatusEnum:** `3` = off, `4` = **on**.

**Probe reading units (common Dell conventions used below):**

| Sensor family | Column | Units |
| --- | --- | --- |
| Temperature | `...700.20.1.6` | **tenths °C** (340 → 34.0°C) |
| Fan speed | `...700.12.1.6` | **RPM** |
| Voltage | `...600.20.1.6` | **millivolts** (232000 → 232.0 V) |
| Amperage (type 23) | `...600.30.1.6` | **tenths A** |
| System power (type 26) | `...600.30.1.6` | **Watts** |
| PSU output rating | `...600.12.1.6` | **tenths W** (16000 → 1600 W) |

---

## 3. MIB / OID map — what iDRAC exposes

| MIB / group | OID prefix | What it provides | Useful for Redfish alt? |
| --- | --- | --- | --- |
| SNMPv2-MIB::system | `.1.3.6.1.2.1.1` | Hostname, uptime, enterprise ID | Partial |
| IF-MIB / IP-MIB / TCP/UDP | `.1.3.6.1.2.1.{2,4,6,7}` | **BMC** network interfaces & stack | No (not host NICs) |
| IDRAC informationGroup | `.1.3.6.1.4.1.674.10892.5.1` | iDRAC identity, FW, service tag, model | Yes |
| IDRAC statusGroup | `.1.3.6.1.4.1.674.10892.5.2` | Global health, storage health, power state | **Yes (primary)** |
| IDRAC notificationGroup | `.1.3.6.1.4.1.674.10892.5.3` | Trap/notification objects (empty on GET) | Traps only |
| systemStateTable | `...5.4.200.10` | Aggregated component health bitmasks | Yes |
| chassisInformationTable | `...5.4.300.10` | Chassis model, ST, height, BIOS-adjacent info | Yes |
| powerSupplyTable | `...5.4.600.12` | PSU presence, status, ratings, FQDD | Yes |
| voltageProbeTable | `...5.4.600.20` | Voltage rails / PG status (+ some readings) | Yes |
| amperageProbeTable | `...5.4.600.30` | PSU current + system power (W) | **Yes** |
| coolingDeviceTable | `...5.4.700.12` | Fan RPM, status, thresholds | **Yes** |
| temperatureProbeTable | `...5.4.700.20` | CPU/inlet/exhaust temps | **Yes** |
| processorDeviceTable | `...5.4.1100.30` | CPU model, cores, speeds, status | Yes |
| memoryDeviceTable | `...5.4.1100.50` | DIMM size, speed, vendor, serial, FQDD | Yes |
| networkDeviceTable | `...5.4.1100.90` | Host NIC name, MAC, FQDD, status | Yes |
| physicalDiskTable | `...5.5.1.20.130.4` | Drive model, size, state, bay FQDD | Yes |
| virtualDiskTable | `...5.5.1.20.140` | RAID volumes, size, media, FQDD | Yes |
| controller / enclosure | `...5.5.1.20.130.{1,3}` | RAID controller + backplane | Yes |

---

## 4. Actual data from this server

### 4.1 Identity & global status

| MIB object | OID | Meaning | Value on server |
| --- | --- | --- | --- |
| sysName | `.1.3.6.1.2.1.1.5.0` | SNMP system name | `DUMMY-HOST-0012` |
| sysObjectID | `.1.3.6.1.2.1.1.2.0` | Enterprise | `.1.3.6.1.4.1.674.10892.5` |
| sysUpTime | `.1.3.6.1.2.1.1.3.0` | BMC uptime | ~10d 21h (at capture) |
| racName | `...5.1.1.1.0` | RAC product name | `Integrated Dell Remote Access Controller 9` |
| racShortName | `...5.1.1.2.0` | Short name | `iDRAC9` |
| racManufacturer | `...5.1.1.4.0` | Manufacturer | `Dell Inc.` |
| racFirmwareVersion | `...5.1.1.5.0` / `...5.1.1.8.0` | FW version | `7.00.00.183` |
| racURL | `...5.1.1.6.0` | Management URL | `https://192.0.2.10:443` |
| systemFQDN | `...5.1.3.1.0` | OS hostname | `host-lab` |
| systemServiceTag | `...5.1.3.2.0` | Service tag | `DUMMY-TAG-0002` |
| systemExpressServiceCode | `...5.1.3.3.0` | Express service code | `DUMMY-ESC-0002` |
| systemModelName | `...5.1.3.12.0` | Model | `PowerEdge R740` |
| systemSystemID | `...5.1.3.13.0` | System ID | `1813` |
| systemNodeID | `...5.1.3.18.0` | Node ID | `DUMMY-TAG-0002` |
| globalSystemStatus | `...5.2.1.0` | Overall health | `3` (ok) |
| systemLCDStatus | `...5.2.2.0` | LCD status | `3` (ok) |
| globalStorageStatus | `...5.2.3.0` | Storage health | `3` (ok) |
| systemPowerState | `...5.2.4.0` | Power | `4` (**on**) |
| systemPowerUpTime | `...5.2.5.0` | Power-on seconds | `2313047` (~26.8 days) |

Chassis row (`...5.4.300.10`): name `Main System Chassis`, manufacturer `Dell Inc.`, model `PowerEdge R740`, BIOS version date `09/26/2025`, BIOS version string `2.25.0`.

### 4.2 Temperatures (≈ Redfish Thermal.Temperatures)

OID base: `.1.3.6.1.4.1.674.10892.5.4.700.20.1`  
Key columns: `.5` status · `.6` reading · `.8` name · `.10` upper critical

| Index | Name | Status | Reading | °C | Upper critical (°C) |
| ---: | --- | ---: | ---: | ---: | ---: |
| 1 | CPU1 Temp | 3 ok | 340 | **34.0** | 90.0 |
| 2 | CPU2 Temp | 3 ok | 380 | **38.0** | 90.0 |
| 3 | System Board Inlet Temp | 3 ok | 240 | **24.0** | 42.0 |
| 4 | System Board Exhaust Temp | 3 ok | 280 | **28.0** | 80.0 |

### 4.3 Fans (≈ Redfish Thermal.Fans)

OID base: `.1.3.6.1.4.1.674.10892.5.4.700.12.1`  
Columns: `.5` status · `.6` RPM · `.8` name · `.19` FQDD

| Index | Name | FQDD | Status | RPM |
| ---: | --- | --- | ---: | ---: |
| 1 | System Board Fan1 | Fan.Embedded.1 | 3 ok | **7920** |
| 2 | System Board Fan2 | Fan.Embedded.2 | 3 ok | **7920** |
| 3 | System Board Fan3 | Fan.Embedded.3 | 3 ok | **7800** |
| 4 | System Board Fan4 | Fan.Embedded.4 | 3 ok | **7800** |
| 5 | System Board Fan5 | Fan.Embedded.5 | 3 ok | **7920** |
| 6 | System Board Fan6 | Fan.Embedded.6 | 3 ok | **7800** |

Lower non-critical threshold observed at 840 RPM; lower critical at 480 RPM.

### 4.4 Power supplies (≈ Redfish Power.PowerSupplies)

OID base: `.1.3.6.1.4.1.674.10892.5.4.600.12.1`

| Index | Name | FQDD | Status | Output rating | Input voltage (raw `.16`) | Rated input (`.14`) |
| ---: | --- | --- | ---: | --- | ---: | ---: |
| 1 | PS1 Status | PSU.Slot.1 | 3 ok | 16000 (1600 W) | 232 | 19200 |
| 2 | PS2 Status | PSU.Slot.2 | 3 ok | 16000 (1600 W) | 232 | 19200 |

Type (`.7`) = `9` on both (AC). Sensor state (`.10`) = present/online.

### 4.5 Amperage / system power (≈ Redfish PowerControl)

OID base: `.1.3.6.1.4.1.674.10892.5.4.600.30.1`

| Index | Name | Status | Reading | Decoded |
| ---: | --- | ---: | ---: | --- |
| 1 | PS1 Current 1 | 3 ok | 4 | **0.4 A** |
| 2 | PS2 Current 2 | 3 ok | 4 | **0.4 A** |
| 3 | System Board Pwr Consumption | 3 ok | 192 | **192 W** |

Power consumption probe also exposes headroom thresholds (`.10`=1920, `.11`=1752).

### 4.6 Voltage probes (≈ Redfish Power.Voltages)

OID base: `.1.3.6.1.4.1.674.10892.5.4.600.20.1` — **42 probes**, all status `3` (ok).

Most entries are Power-Good (PG) discrete sensors (no numeric reading). Numeric readings present:

| Index | Name | Reading (mV) | Decoded |
| ---: | --- | ---: | --- |
| 33 | PS1 Voltage 1 | 232000 | **232.0 V** |
| 34 | PS2 Voltage 2 | 232000 | **232.0 V** |
| 37 | CPU1 VCORE VR | 1790 | **1.790 V** |
| 38 | CPU2 VCORE VR | 1780 | **1.780 V** |
| 39–42 | CPU{1,2} MEM{012,345} VR | 1220 | **1.220 V** |

Other named PG sensors (status-only): System Board DIMM/NDC/BP/SW PG, CPU1/2 MEM VDDQ/VPP/VTT PG, VCORE/FIVR/VSA PG, PS PG FAIL, etc.

### 4.7 Processors (≈ Redfish Processors)

OID base: `.1.3.6.1.4.1.674.10892.5.4.1100.30.1`

| Field | CPU.Socket.1 | CPU.Socket.2 |
| --- | --- | --- |
| Status (`.5`) | 3 ok | 3 ok |
| Manufacturer (`.8`) | Intel | Intel |
| Brand string (`.23`) | Intel(R) Xeon(R) Silver 4208 CPU @ 2.10GHz | same |
| Model / stepping (`.16`) | Model 85 Stepping 7 | same |
| Current speed MHz (`.12`) | 2100 | 2100 |
| Max speed MHz (`.11`) | 4000 | 4000 |
| External clock (`.13`) | 9600 | 9600 |
| Voltage ×10 mV? (`.14`) | 14600 | 14600 |
| Core count (`.17`) | 8 | 8 |
| Enabled cores (`.18`) | 8 | 8 |
| Thread count (`.19`) | 8 | 8 |
| FQDD (`.26`) | CPU.Socket.2 / CPU.Socket.1 (index order inverted vs name) | |

### 4.8 Memory (≈ Redfish Memory)

OID base: `.1.3.6.1.4.1.674.10892.5.4.1100.50.1` — **8 DIMMs**, all status `3` (ok).

| FQDD | Bank | Size (KB) | Size | Speed (MHz) | Config speed | Manufacturer | Part | Serial |
| --- | ---: | ---: | --- | ---: | ---: | --- | --- | --- |
| DIMM.Socket.A11 | A | 33554432 | **32 GB** | 3200 | 2400 | Micron Technology | 36ASF4G72PZ-3G2E7 | DUMMY-SN-0039 |
| DIMM.Socket.A6 | A | 33554432 | 32 GB | 3200 | 2400 | Micron Technology | 36ASF4G72PZ-3G2E7 | DUMMY-SN-0040 |
| DIMM.Socket.A5 | A | 33554432 | 32 GB | 3200 | 2400 | Micron Technology | 36ASF4G72PZ-3G2E7 | DUMMY-SN-0044 |
| DIMM.Socket.A12 | A | 33554432 | 32 GB | 3200 | 2400 | Micron Technology | 36ASF4G72PZ-3G2E7 | DUMMY-SN-0045 |
| DIMM.Socket.B3 | B | 33554432 | 32 GB | 3200 | 2400 | Micron Technology | 36ASF4G72PZ-3G2E7 | DUMMY-SN-0041 |
| DIMM.Socket.B8 | B | 33554432 | 32 GB | 3200 | 2400 | Micron Technology | 36ASF4G72PZ-3G2E7 | DUMMY-SN-0042 |
| DIMM.Socket.B2 | B | 33554432 | 32 GB | 3200 | 2400 | Micron Technology | 36ASF4G72PZ-3G2E7 | DUMMY-SN-0043 |
| DIMM.Socket.B9 | B | 33554432 | 32 GB | 3200 | 2400 | Micron Technology | 36ASF4G72PZ-3G2E7 | DUMMY-SN-0046 |

**Total populated memory: 256 GB.**

### 4.9 Host NICs (≈ Redfish EthernetInterfaces)

OID base: `.1.3.6.1.4.1.674.10892.5.4.1100.90.1` — status column `.3` = ok for all.

| FQDD | Description | MAC | Vendor |
| --- | --- | --- | --- |
| NIC.Slot.3-1 | HPE Eth 10/25Gb 2p 640SFP28 Adptr - NIC | 02:00:00:00:00:09 | (slot NIC) |
| NIC.Slot.3-2 | HPE Eth 10/25Gb 2p 640SFP28 Adptr - NIC | 02:00:00:00:00:0A | (slot NIC) |
| NIC.Integrated.1-1-1 | QLogic 577xx/578xx 10 Gb BCM57800 | 02:00:00:00:00:05 | QLogic |
| NIC.Integrated.1-2-1 | QLogic 577xx/578xx 10 Gb BCM57800 | 02:00:00:00:00:06 | QLogic |
| NIC.Integrated.1-3-1 | QLogic 577xx/578xx 1 Gb BCM57800 | 02:00:00:00:00:07 | QLogic |
| NIC.Integrated.1-4-1 | QLogic 577xx/578xx 1 Gb BCM57800 | 02:00:00:00:00:08 | QLogic |

Note: IF-MIB on this endpoint describes **iDRAC** interfaces (`eth0`/`bond0`/`usb*`), not these host ports.

### 4.10 Storage (≈ Redfish Storage)

#### Virtual disks

OID base: `.1.3.6.1.4.1.674.10892.5.5.1.20.140.1.1`

| Name | FQDD | Size (MB) | ≈ Size | Bus | Media | State (`.4`) |
| --- | --- | ---: | --- | --- | --- | ---: |
| OS_DISK | Disk.Virtual.0:RAID.Slot.6-1 | 113920 | **~111 GB** | SATA | SSD | 2 |
| DATA_DISK | Disk.Virtual.1:RAID.Slot.6-1 | 7628160 | **~7.27 TB** | SATA | SSD | 2 |

Display: `Virtual Disk {0,1} on RAID Controller in Slot 6`. Layout (`.13`): OS=3, DATA=4. Stripe size (`.14`) = 10. Read policy etc. present in raw dump.

#### Physical disks (8 SSDs)

OID base: `...5.5.1.20.130.4.1` — state `.4` = 3 (ok) for all.

| Bay FQDD | Model | Size (MB) | ≈ Size |
| --- | --- | ---: | --- |
| Disk.Bay.0:...RAID.Slot.6-1 | INTEL SSDSC2BB12 | 113920 | ~111 GB |
| Disk.Bay.1:... | INTEL SSDSC2CW12 | 113920 | ~111 GB |
| Disk.Bay.2:... | INTEL SSDSC2BB01 | 1525632 | ~1.45 TB |
| Disk.Bay.3:... | INTEL SSDSC2BB01 | 1525632 | ~1.45 TB |
| Disk.Bay.4:... | INTEL SSDSC2BB01 | 1525632 | ~1.45 TB |
| Disk.Bay.5:... | INTEL SSDSC2BB01 | 1525632 | ~1.45 TB |
| Disk.Bay.6:... | INTEL SSDSC2BB01 | 1525632 | ~1.45 TB |
| Disk.Bay.7:... | INTEL SSDSC2BB01 | 1525632 | ~1.45 TB |

Enclosure: `Enclosure.Internal.0-1:RAID.Slot.6-1` / “Backplane 1 on Connector 0 of RAID Controller in Slot 6”.

---

## 5. Suggested SNMP polling profile (Redfish substitute)

Minimal periodic set (health + live sensors):

```text
.1.3.6.1.4.1.674.10892.5.2                         # global status + power state   ~0.03s
.1.3.6.1.4.1.674.10892.5.4.700.12                  # fans                          ~0.13s
.1.3.6.1.4.1.674.10892.5.4.700.20                  # temperatures                  ~0.08s
.1.3.6.1.4.1.674.10892.5.4.600.30                  # power consumption / amps     ~0.05s
.1.3.6.1.4.1.674.10892.5.4.600.12                  # PSU status                    ~0.05s
```

**Expected wall time ≈ 0.3–0.5 s** per poll cycle (sequential walks); lower with parallel SNMP or bulk GET of selected columns.

Inventory / slower cadence (minutes–hours):

```text
.1.3.6.1.4.1.674.10892.5.1           # identity
.1.3.6.1.4.1.674.10892.5.4.1100.30   # CPUs
.1.3.6.1.4.1.674.10892.5.4.1100.50   # DIMMs
.1.3.6.1.4.1.674.10892.5.4.1100.90   # NICs
.1.3.6.1.4.1.674.10892.5.5.1.20      # storage
.1.3.6.1.4.1.674.10892.5.4.600.20    # voltage inventory (heavier)
```

### Redfish coverage vs gaps

| Redfish area | SNMP coverage on this BMC |
| --- | --- |
| System health / power state | Strong (`statusGroup`) |
| Thermal (temps + fans) | Strong |
| Power (PSU, Watts, rails) | Strong |
| Processors / Memory | Strong (inventory + status) |
| Host NICs (identity/MAC) | Good (not host link/speed counters) |
| Storage (PD/VD/controller) | Strong |
| OS-level metrics, SEL log stream, accounts, virtual media, firmware update | Weak / not via these GET tables (use traps or Redfish) |
| BMC IP interface metrics | IF-MIB (BMC only) |

---

## 6. References

MIB reference: Dell **IDRAC-MIB-SMIv2** under enterprise `674.10892.5` ([LibreNMS copy](https://github.com/librenms/librenms-mibs/blob/master/IDRAC-MIB-SMIv2) / Dell OpenManage SNMP Reference).
