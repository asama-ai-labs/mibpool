# Lenovo XCC SNMP Inventory — ThinkSystem SR630 V2 BMC

Alternative to Redfish polling for BMC hardware telemetry.

| Field | Value |
| --- | --- |
| Target BMC | `192.0.2.12` |
| SNMP | **v3**, `-l NoAuthNoPriv -u <user>` |
| Captured | 2026-07-14 |
| sysDescr | `Linux XCC-7Z71-DUMMY-SN-0145 4.14.262-xcc ... armv7l` |
| sysName | `XCC-7Z71-DUMMY-SN-0145` |
| sysObjectID | `.1.3.6.1.4.1.19046.11.1` |
| Enterprise OID | `.1.3.6.1.4.1.19046` (Lenovo XCC / IMM-MIB family) |
| Server | ThinkSystem SR630 V2 |
| Machine type / model | `7Z71` / `CTO1WW` |
| Serial | `DUMMY-SN-0145` |
| UUID | `00000000000040008000000000000004` |
| XCC FW (active) | `AFBT30P 2.93` (2023-03-24) |
| UEFI | `AFE122G 1.50` (2023-02-07) |

Companion inventories: [Dell iDRAC](dell-idrac-snmp-inventory.md) · [HPE iLO](hp-ilo-snmp-inventory.md).

```bash
# From a host that can reach the BMC
snmpwalk -v3 -l NoAuthNoPriv -u <user> -On 192.0.2.12 .1
snmpbulkwalk -v3 -l NoAuthNoPriv -u <user> -On 192.0.2.12 .1

# Preferred: walk XCC branches individually (avoid root .19046 when flaky)
snmpwalk -v3 -l NoAuthNoPriv -u <user> -On 192.0.2.12 .1.3.6.1.4.1.19046.11.1.1.1
```

### Important reliability note

This XCC’s proprietary MIB under `19046` is **unstable** when PCIe tables are walked. **Full runbook:** [lenovo-xcc-pcie-walk-issue.md](lenovo-xcc-pcie-walk-issue.md).

Summary:

- Walking **`1.3.6.1.4.1.19046.11.1.1.14.2.1`** (`adapterGenericTable`) returns **`genError`** and then the **entire `.19046` tree disappears** until the BMC SNMP agent restarts.
- Default exporter modules (`inventory`, `telemetry`) **do not** walk PCIe. Use `module=pcie` only on-demand — never on the same schedule as health/inventory polls.
- While “healthy”, **branch walks** of `.19046.11.1.1.{1,2,3,5,10,11,12}` work and return Redfish-relevant data.
- Blind full `.1` walks often return only Net-SNMP / HOST-RESOURCES (XCC Linux OS), **without** hardware sensors — do not treat that as “no hardware MIB”.

Hardware inventory values below come from successful branch walks (`xcc_br_*.txt`, `probe_19046.txt`) before the agent dropped the MIB.

---

## 1. Walk timings

Measured with (`-t 10 -r 2 -On -Oe`).

### Overall

| Walk | OID | Time (s) | OID lines | Notes |
| --- | --- | ---: | ---: | --- |
| Full tree (`snmpwalk`) | `.1` | **11.68** | 4782 | Mostly HR-MIB + Net-SNMP; XCC HW often missing |
| Full tree (`snmpbulkwalk`) | `.1` | **4.23** | 4782 | Same content, faster |
| HOST-RESOURCES alone | `.1.3.6.1.2.1.25` | 4.49 | 2243 | XCC OS filesystem / processes |
| Lenovo enterprise when available | `.1.3.6.1.4.1.19046` | ~19 (first probe) | 1906 | Ends in `genError` on PCIe col |
| Live sensors (temps+volts+fans+power scalars+PSU+drives) | multiple | **3.72** | 356 | Recommended poll set |
| Redfish-alt + inventory (+PCIe) | multiple | **7.20** | 705 | `genError` on last PCIe string OID |

### XCC proprietary branches (when MIB is up)

| Branch | OID | Time (s) | Lines | Content |
| --- | --- | ---: | ---: | --- |
| Temps | `...11.1.1.1` | 1.07 | 100 | Temperature sensors |
| Voltages | `...11.1.1.2` | 0.65 | 45 | Board rails / battery |
| Fans | `...11.1.1.3` | 1.48 | 161 | Fan % + RPM |
| Inventory / FW / CPU / DIMM | `...11.1.1.5` | 1.69 | 308 | Identity, FW, VPD |
| Users (sample) | `...11.1.1.6` | 0.06 | 3 | e.g. `USERID` |
| LEDs | `...11.1.1.8` | 0.88 | 222 | Status LEDs |
| Power (+ history) | `...11.1.1.10` | **5.19** | 987 | Power scalars + dense history |
| PSUs | `...11.1.1.11` | 0.10 | 13 | PSU part/serial/state |
| Drives | `...11.1.1.12` | 0.07 | 19 | Drive health slots |
| PCIe | `...11.1.1.14` | 2.67 | 46 | Ends with **genError** |

**Polling recommendation:** walk `1+2+3+10.1+11` only (~3–4s). Avoid `19046` root, avoid full `.1` for hardware, skip `10` history and `14` unless needed.

---

## 2. Status / units decoding

Lenovo XCC tables largely return **STRING** readings already in human units:

| Family | Reading column | Units / format |
| --- | --- | --- |
| Temperature | `...1.2.1.3` | °C (string), e.g. `"33"`; DTS may be negative margin |
| Voltage | `...2.2.1.3` | Volts (string), e.g. `"12.096"` |
| Fan speed | `...3.2.1.3` | `" 30% of maximum"` |
| Fan RPM | `...3.2.1.8` (`fanCritLimitLow`) | Current tach RPM (Gauge32; MIB name says low critical limit — do not treat as max) |
| Health text | `...*.11` / PSU `.6` / drive `.3` | `"Normal"` |
| Power history | `...10.3.1.1.3` | Watts (~220 W in samples) |

---

## 3. MIB / OID map — what XCC exposes

### A. Lenovo XCC proprietary (hardware — Redfish alt)

Base: `.1.3.6.1.4.1.19046.11.1.1`

| Branch | OID suffix | What it provides | Useful for Redfish alt? |
| --- | --- | --- | --- |
| Temperature table | `.1` | Ambient/exhaust/CPU/DIMM/PCH temps | **Yes** |
| Voltage table | `.2` | 12V/5V/3.3V/CMOS battery | **Yes** |
| Fan table | `.3` | 16 tach sensors (8 front + 8 rear) | **Yes** |
| System inventory | `.5` | Model, SN, UUID, FW inventory, CPU, DIMM, VPD, config events | **Yes** |
| Local users | `.6` | Account names (limited) | Partial |
| LED table | `.8` | Chassis/DIMM/fan LEDs | Partial |
| Power | `.10` | Instant/max/history power | **Yes** (skip hist for polls) |
| PSU table | `.11` | PSU FRU + Normal/Fault | **Yes** |
| Drive table | `.12` | Drive / M.2 status | Partial |
| PCIe table | `.14` | Adapters / slots (walk may crash agent) | Caution |

### B. Always present Net-SNMP / standard MIBs (XCC Linux OS — not host HW)

| MIB | OID | Lines (full walk) | Notes |
| --- | --- | ---: | --- |
| SNMPv2 system | `.1.3.6.1.2.1.1` | 38 | sysName = XCC hostname |
| IF-MIB | `.1.3.6.1.2.1.2` | 111 | BMC NICs: `lo`, `eth0`, `eth1`, `usb0`, `sit0` |
| IP/TCP/UDP/ICMP | `.1.3.6.1.2.1.{4,5,6,7}` | ~760 | BMC stack |
| HOST-RESOURCES | `.1.3.6.1.2.1.25` | 2243 | BMC memory/fs/processes |
| UCD-SNMP | `.1.3.6.1.4.1.2021` | ~95 | load/mem |
| NET-SNMP | `.1.3.6.1.4.1.8072` | 1197 | agent internals |

These do **not** replace Redfish System/Chassis hardware telemetry.

---

## 4. Actual data from this server

### 4.1 Identity & firmware

| Object (logical) | OID | Value |
| --- | --- | --- |
| Machine type | `...5.2.1.1.0` | `7Z71` |
| Model | `...5.2.1.2.0` | `CTO1WW` |
| Serial | `...5.2.1.3.0` | `DUMMY-SN-0145` |
| UUID | `...5.2.1.4.0` | `00000000000040008000000000000004` |
| Product name | `...5.2.1.5.0` | `ThinkSystem SR630 V2` |
| BMC (Active/Primary) | `...5.1.1.2/3.{1,2}` | `AFBT30P 2.93` (2023-03-24) |
| BMC (Backup) | `...5.1.1.{2,3}.3` | `AFBT24X 2.24` (2022-11-21) |
| UEFI | `...5.1.1.{2,3}.4` | `AFE122G 1.50` (2023-02-07) |
| LXPM | `...5.1.1.{2,3}.5` | `XWL116G 3.19` (2022-09-22) |
| LXPM Win/Linux drivers | `.6` / `.7` | `XWL316C 3.19` / `XWL216D 3.19` |

System board FRU (`5.17`): part `03GY115`, SN `DUMMY-SN-0140`, mfr `LNVO`.

### 4.2 Temperatures (≈ Redfish Thermal.Temperatures)

OID base: `.1.3.6.1.4.1.19046.11.1.1.1.2.1`  
Columns: `.2` name · `.3` reading °C · `.4` non-critical-ish · `.11` status

| Idx | Name | °C | Status |
| ---: | --- | ---: | --- |
| 1 | Ambient Temp | **22** | Normal |
| 2 | Exhaust Temp | **35** | Normal |
| 3 | CPU 1 Temp | **33** | Normal |
| 4 | CPU 1 DTS | -51.0 | Normal |
| 5 | CPU 2 Temp | **32** | Normal |
| 6 | CPU 2 DTS | -51.0 | Normal |
| 7 | DIMM 3 Temp | **30** | Normal |
| 8 | DIMM 19 Temp | **29** | Normal |
| 9 | PCH Temp | **36** | Normal |

### 4.3 Fans (≈ Redfish Thermal.Fans)

OID base: `.1.3.6.1.4.1.19046.11.1.1.3.2.1` — **16 tach sensors**

| Sensors | Speed (`.3`) | RPM (`.8` / `fanCritLimitLow`) | Status |
| --- | --- | ---: | --- |
| Fan 1–8 Front Tach | ~29–30% of maximum | **2432** (current, not max) | Normal |
| Fan 1–8 Rear Tach | ~29–30% of maximum | **2052** (current, not max) | Normal |

### 4.4 Voltages (≈ Redfish Power.Voltages)

OID base: `.1.3.6.1.4.1.19046.11.1.1.2.2.1`

| Name | Reading (V) | Upper | Lower | Status |
| --- | ---: | ---: | ---: | --- |
| SysBrd 12V | **12.096** | 13.216 | 10.808 | Normal |
| SysBrd 5V | **4.937** | 5.499 | 4.493 | Normal |
| SysBrd 3.3V | **3.271** | 3.627 | 2.976 | Normal |
| CMOS Battery | **2.808** | — | 2.249 | Normal |

### 4.5 Power (≈ Redfish PowerControl)

OID base: `.1.3.6.1.4.1.19046.11.1.1.10.1`

| OID | Observed value | Interpretation |
| --- | ---: | --- |
| `...10.1.3.0` | **561** | Instant / reported system power (W) |
| `...10.1.5.0` | 888 | Related max/ceiling field |
| `...10.1.7.0` | 789 | Related power field |
| `...10.1.8.0` | 1371 | Related power field |
| `...10.1.9.0` | 2160 | Matches redundant module capacity (W) |
| History `...10.3.1.1.3.*` | **~219–221** | ~12‑min samples average Watts |

Power modules (`...10.2.1`): **Power Module Redundant** active (cap **2160 W**, util field 37); Non-Redundant inactive (cap 3600 W).

### 4.6 Power supplies (≈ Redfish Power.PowerSupplies)

OID base: `.1.3.6.1.4.1.19046.11.1.1.11.2.1`

| Idx | Name | Model/part (`.4`) | Serial (`.5`) | FRU string (`.3`) | Status |
| ---: | --- | --- | --- | --- | --- |
| 1 | PSU 1 | 03KK305 | DUMMY-SN-0143 | SP57B07048 | **Normal** |
| 2 | PSU 2 | 03KK305 | DUMMY-SN-0144 | SP57B07048 | **Normal** |

### 4.7 Processors (≈ Redfish Processors)

OID base: `.1.3.6.1.4.1.19046.11.1.1.5.20.1`

| CPU | Brand string | Speed MHz | Cores | Threads | Status |
| --- | --- | ---: | ---: | ---: | --- |
| CPU 1 | Intel(R) Xeon(R) Platinum 8360Y CPU @ 2.40GHz | 3500 (rated field) | 36 | 72 | Normal |
| CPU 2 | Intel(R) Xeon(R) Platinum 8360Y CPU @ 2.40GHz | 3500 | 36 | 72 | Normal |

SKU `10917540` appears in inventory events.

### 4.8 Memory (≈ Redfish Memory)

OID base: `.1.3.6.1.4.1.19046.11.1.1.5.21.1` — **2 DIMMs populated** in this capture

| Name | Part | Serial | Type | Size GB | Speed MT/s | FRU | Status |
| --- | --- | --- | --- | ---: | ---: | --- | --- |
| DIMM_3 | HMAA8GR7CJR4N-XN | DUMMY-SN-0142 | DDR4 | **64** | 3200 | 02JK971 | Normal |
| DIMM_19 | HMAA8GR7CJR4N-XN | DUMMY-SN-0141 | DDR4 | **64** | 3200 | 02JK971 | Normal |

**Total populated: 128 GB** (SK Hynix). Config-change history (`5.18`) shows other DIMMs were previously added/removed.

### 4.9 Drives (≈ Redfish Storage — status only)

OID base: `.1.3.6.1.4.1.19046.11.1.1.12.2.1`

| Name | Status |
| --- | --- |
| Drive 0–3 | Normal |
| M2 Drive 0–1 | Normal |

Detailed model/capacity not in this table. M.2 kit FRU: `ThinkSystem M.2 SATA 2-Bay RAID Enablement Kit` SN `DUMMY-SN-0136`.

### 4.10 PCIe / NICs (≈ Redfish Chassis / adapters)

From inventory events + PCIe table (`...14.2.1`):

| Location | Adapter |
| --- | --- |
| PCI Slot 1 | Broadcom 57508 100GbE QSFP56 2-port PCIe 4 Ethernet Adapter (SN `DUMMY-SN-0149`) |
| PCI Slot 3 | NetworkAdapter (details sparse) |
| PCI Slot 7 | ThinkSystem M.2 SATA 2-Bay RAID Enablement Kit |
| Onboard | SATA / SSATA controllers + other onboard adapters |

**Caution:** walking `...14.2.1` triggers **`genError`** and drops the entire Lenovo proprietary MIB until BMC/SNMP restart. See [lenovo-xcc-pcie-walk-issue.md](lenovo-xcc-pcie-walk-issue.md).

### 4.11 Other FRUs (from VPD `5.17`)

| Component | Part | Serial | Mfr |
| --- | --- | --- | --- |
| PCIe Riser 1 | 02YE107 | DUMMY-SN-0138 | LNVO |
| PCIe Riser 2 | 02YE108 | DUMMY-SN-0139 | LNVO |
| HDD BP 1 | 02YE080 | DUMMY-SN-0137 | LNVO |
| M2 Card | 01PE604 | DUMMY-SN-0136 | LENOVO |

---

## 5. Suggested SNMP polling profile (Redfish substitute)

Minimal periodic set (when proprietary MIB is responsive):

```text
.1.3.6.1.4.1.19046.11.1.1.1          # temperatures     ~1.1s
.1.3.6.1.4.1.19046.11.1.1.2          # voltages         ~0.7s
.1.3.6.1.4.1.19046.11.1.1.3          # fans             ~1.5s
.1.3.6.1.4.1.19046.11.1.1.10.1       # power scalars    (subset of 10)
.1.3.6.1.4.1.19046.11.1.1.11         # PSU              ~0.1s
```

**Expected ≈ 3–4 s** (matches timed `live_sensors` **3.72 s** including identity/drives).

Inventory cadence (minutes–hours):

```text
.1.3.6.1.4.1.19046.11.1.1.5          # FW / CPU / DIMM / VPD
.1.3.6.1.4.1.19046.11.1.1.12         # drive status
# DO NOT poll .14 / module=pcie on a schedule — see docs/lenovo-xcc-pcie-walk-issue.md
```

### Operational guidance vs Dell / HPE

| Topic | Lenovo XCC finding |
| --- | --- |
| Auth | SNMPv3 user `<user>` / NoAuthNoPriv (as configured here) |
| Stability | **Worse** than Dell/HPE — PCIe walk crashes agent ([runbook](lenovo-xcc-pcie-walk-issue.md)) |
| Fan data | Better than HPE here (explicit % + RPM) |
| Storage detail | Weaker than Dell (status names mostly) |
| Full `.1` walk | Misleading — often Net-SNMP only |
| Recovery | Wait for/force SNMP service restart on XCC; re-check `...11.1.1.1.1.0` |

### Redfish coverage vs gaps

| Redfish area | SNMP coverage |
| --- | --- |
| Identity / FW inventory | Strong (when MIB up) |
| Thermal temps + fans | Strong |
| Power supplies + power W | Strong |
| Processors / Memory | Strong (populated modules) |
| Drive health | Partial |
| PCIe / NIC inventory | Partial; walk hazard |
| SEL / accounts / virtual media / update actions | Weak / not via these GET tables |

---

## 6. References

MIB reference: Lenovo **XClarity Controller / IMM-MIB** under enterprise `19046.11.1`.
