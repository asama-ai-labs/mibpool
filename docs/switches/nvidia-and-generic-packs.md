# NVIDIA / Mellanox and generic switch packs

Two switch packs that emit the canonical `snmp_switch_*` metrics described in
[snmp-canonical-metrics.md](snmp-canonical-metrics.md).

## `nvidia`: NVIDIA / Mellanox (Onyx and Cumulus Linux)

One pack covers both OS families. They answer the same standard MIBs, and each one
adds a different source of hardware health, so the two sources never describe the
same entity.

| | Onyx (MLNX-OS) | Cumulus Linux |
|---|---|---|
| sysObjectID | `1.3.6.1.4.1.33049.*` (MELLANOX-SMI-MIB / MELLANOX-PRODUCTS-MIB) | `1.3.6.1.4.1.40310` (bare enterprise OID) |
| Temperatures | ENTITY-SENSOR-MIB, type celsius(8), scaled by `entPhySensorPrecision` | same |
| PSU / fan health | MELLANOX-ENTITY-STATE-MIB `mellanoxEntStateModuleCurrentState` on entPhysicalClass 6 / 7 | `entPhySensorOperStatus` on the PSU / fan entities (Cumulus has no ENTITY-STATE-MIB) |
| Module health | `mellanoxEntStateModuleCurrentState` on class 9 → `snmp_switch_card_health_info` | – |
| system_info | chassis entity: `entPhysicalModelName`, `entPhysicalSoftwareRev` | model from the chassis `entPhysicalDescr` (ONIE product name), version from sysDescr |
| Status | written from the MIBs | checked against LibreNMS recordings (Cumulus VX 4.4, Edgecore AS4610 on Cumulus 3.5) |

Interfaces, EtherLike errors, HOST-RESOURCES, UCD load, ENTITY inventory, LLDP, LAG and
FDB come from `common/standard_*.yaml`. Port entities (class 10) with a vendor name
become `snmp_switch_transceiver_info`, matched to the interface by name.

Health mapping:

| Source value | health |
|---|---|
| Mellanox ModuleStateType ok(1) / disabled(2) / reset(3) / missing(4) / criticalFault(5) / nonCriticalFault(6) / unknown(7) | OK / Critical / Warning / NotPresent / Critical / Warning / Unknown |
| EntitySensorStatus ok(1) / unavailable(2) / nonoperational(3) | OK / Unknown / Critical |

Not covered:

- A Cumulus agent left on the net-snmp default sysObjectID (`1.3.6.1.4.1.8072.3.2.10`)
  is not claimed: that OID is shared by every net-snmp Linux host. Set
  `sysobjectid 1.3.6.1.4.1.40310` in the Cumulus snmpd configuration.
- MELLANOX-IF-VPI-MIB (InfiniBand port state, frame-size histograms) and
  MELLANOX-ENTITY-MIB (GUID, ASIC revision) have no canonical metric and are not walked.
- Fan speeds (ENTITY-SENSOR rpm) have no canonical switch metric yet.

## `switch_generic`: fallback for unclaimed switches

Used when no vendor pack claims the sysObjectID. Profile: `fallback: 20`,
`requires_oid: 1.3.6.1.2.1.17.1.1` (BRIDGE-MIB `dot1dBaseBridgeAddress`), no
sysObjectID list. A device that does not answer BRIDGE-MIB is not taken.

Standard MIBs only: the shared interface / host / ENTITY / LLDP / LAG / FDB mappings,
ENTITY-SENSOR-MIB temperatures (type 8, scaled by precision), ENTITY-STATE-MIB
`entStateOper` for PSU and fan health, and `snmp_switch_system_info` from SNMPv2-MIB
plus the single ENTITY chassis (model, serial, hw_rev, software revision,
`entPhysicalMfgName`). The manufacturer label is left out when the chassis entity has
none; the pack does not guess it from sysDescr.

Checked against LibreNMS recordings of Dell OS9 (Z9100-ON, S4048-ON) and a Supermicro
blade switch.
