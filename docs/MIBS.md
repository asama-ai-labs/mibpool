# MIBs

mibpool does not ship MIB files. MIBs are copyrighted by their publishers, so the repository records only which MIB each pack was built from and where to download it.

You never need MIBs to run mibpool. The exporter reads the generated walk config that is committed under `deploy/generated/` and in `deploy/snmp_telemetry.yml` and `deploy/snmp_inventory.yml`. MIBs are needed only to run `deploy/regenerate.sh`, which you do after you change a generator file in `deploy/generators/`.

## Downloading

```bash
./deploy/scripts/download_mibs.sh
```

The script reads [`deploy/mibs.lock`](../deploy/mibs.lock). For each file the lock gives the URL, pinned to a commit or a versioned release, and the file's sha256. The script downloads into `.cache/mibs/` (ignored by git) and refuses any file whose hash does not match. A file that is already there and matches is not downloaded again. `deploy/regenerate.sh` runs the script first.

Settings:

| Variable | Default | Purpose |
| --- | --- | --- |
| `MIBDIR` | `.cache/mibs` | Where MIBs are written; `regenerate.sh` mounts it into the generator container |
| `MIB_LOCAL_DIR` | `mibs-local/` (ignored by git) | Where to put MIBs that need a manual download |
| `MIB_LOCK` | `deploy/mibs.lock` | Lock file to read |

### Manual downloads

One MIB has no public download:

| File | Needed by | Where to get it |
| --- | --- | --- |
| `PANDUIT-PDU-MIB.mib` (`.19536.16`) | `pdu_panduit` generator | Inside the firmware package for your Panduit PDU, from the [Panduit download center](https://www.panduit.com/en/support/download-center/power-distribution-units.html). Copy it to `mibs-local/PANDUIT-PDU-MIB.mib`. |

Without the file, `deploy/regenerate.sh` skips `pdu_panduit` and keeps its committed output. A generator lists the manual MIBs it needs with a `# requires-manual-mib: <file>` comment.

### Updating a MIB

1. Change the URL in `deploy/mibs.lock`, keeping it pinned to a commit or a versioned file.
2. Download the file and put its sha256 in the lock: `curl -fsSL <url> | shasum -a 256`.
3. Run `./deploy/regenerate.sh` and review the diff under `deploy/generated/`. A newer revision of a MIB usually only adds enum values or objects. A removed or renamed object breaks the packs that use it.

## MIBs used

"Pack" means a vendor pack under `deploy/normalize/` is built from the MIB. "Planned" means the MIB is downloaded for a pack that does not exist yet.

### Standard

| Module | Revision | Source | Status |
| --- | --- | --- | --- |
| SNMPv2-SMI, SNMPv2-TC, SNMPv2-CONF, SNMPv2-MIB, SNMP-FRAMEWORK-MIB | 2002-10 | net-snmp | Pack (all) |
| IF-MIB, IP-MIB, INET-ADDRESS-MIB, IPV6-TC, HCNUM-TC, EtherLike-MIB, BRIDGE-MIB | 2000–2006 | net-snmp | Pack (switch) |
| HOST-RESOURCES-MIB, UCD-SNMP-MIB, NET-SNMP-MIB, NET-SNMP-TC | 2000–2016 | net-snmp | Pack |
| ENTITY-MIB, IANA-ENTITY-MIB, UUID-TC-MIB | 2013–2015 | LibreNMS | Pack (switch) |
| LLDP-MIB, P-BRIDGE-MIB, Q-BRIDGE-MIB, IEEE8023-LAG-MIB, RMON2-MIB | 2005–2020 | LibreNMS | Pack (switch) |
| IANAifType-MIB, IANA-ADDRESS-FAMILY-NUMBERS-MIB | 2026-10, 2021-10 | LibreNMS | Pack (switch) |
| ENTITY-SENSOR-MIB, ENTITY-STATE-MIB, ENTITY-STATE-TC-MIB, IANAPowerStateSet-MIB | 2002–2015 | LibreNMS | Pack: Arista, NVIDIA, `switch_generic`, `server_generic` |
| UPS-MIB (RFC 1628) | 1994-02 | LibreNMS | Pack: `ups_generic` |
| RFC1213-MIB | — | LibreNMS | Dependency |

### Server

| Vendor | Modules | Revision | Source | Status |
| --- | --- | --- | --- | --- |
| Dell iDRAC | IDRAC-MIB-SMIv2 | 2015-01 | librenms-mibs | Pack |
| HPE iLO | CPQ*-MIB (HPE MIB kit 11.85) | 11.85 | hpe.com | Pack |
| Lenovo XCC | LENOVO-SMI-MIB, LENOVO-PRODUCTS-MIB, LENOVO-XCC-MIB, LENOVO-XCC-ALERT-MIB | 2016–2017 | LibreNMS | Pack |
| Supermicro | SUPERMICRO-SMI, ATEN-IPMI-MIB, SUPERMICRO-HEALTH-MIB | 2001–2009 | LibreNMS | Pack (experimental): `supermicro` reads ATEN-IPMI-MIB, and SUPERMICRO-HEALTH-MIB when the BMC has it |

### Switch

| Vendor | Modules | Revision | Source | Status |
| --- | --- | --- | --- | --- |
| Dell OS10 | DELLEMC-OS10-SMI-MIB, -TC-MIB, -PRODUCTS-MIB, -CHASSIS-MIB, -BGP4V2-MIB, -PORT-SECURITY-MIB | 2017–2020 | netdisco-mibs | Pack |
| Cisco NX-OS / IOS-XE | CISCO-SMI, CISCO-TC, CISCO-PRODUCTS-MIB, CISCO-ENTITY-SENSOR-MIB, CISCO-ENTITY-FRU-CONTROL-MIB, CISCO-ENTITY-VENDORTYPE-OID-MIB, CISCO-ENTITY-EXT-MIB, CISCO-ENVMON-MIB, CISCO-PROCESS-MIB, CISCO-MEMORY-POOL-MIB, CISCO-ENHANCED-MEMPOOL-MIB, CISCO-QOS-PIB-MIB | 2007–2024 | LibreNMS | Pack: `switch_cisco` uses ENTITY-SENSOR, ENTITY-FRU-CONTROL, ENVMON and PROCESS |
| | CISCO-SYSTEM-EXT-MIB | 2016-06 | netdisco-mibs | Planned |
| Juniper | JUNIPER-SMI, JUNIPER-MIB, JUNIPER-CHASSIS-DEFINES-MIB, JUNIPER-DOM-MIB, JUNIPER-ALARM-MIB, JUNIPER-EX-SMI, JUNIPER-VIRTUALCHASSIS-MIB | 2003–2024 | netdisco-mibs | Pack: `switch_juniper` uses JUNIPER-MIB (jnxBox, jnxContents, jnxOperating) |
| Arista | ARISTA-SMI-MIB, ARISTA-ENTITY-SENSOR-MIB, ARISTA-GENERAL-MIB, ARISTA-IF-MIB | 2014–2023 | LibreNMS | Pack: `switch_arista` reads the standard ENTITY-SENSOR and ENTITY-STATE tables |
| | ARISTA-PRODUCTS-MIB, ARISTA-HARDWARE-UTILIZATION-MIB | 2016–2023 | netdisco-mibs | Planned |
| NVIDIA / Mellanox Onyx | MELLANOX-SMI-MIB, MELLANOX-PRODUCTS-MIB, MELLANOX-ENTITY-MIB, MELLANOX-ENTITY-STATE-MIB, MELLANOX-IF-VPI-MIB | 2013–2020 | netdisco-mibs | Pack: `nvidia` (Onyx and Cumulus) uses MELLANOX-ENTITY-STATE-MIB and standard MIBs; PRODUCTS for the sysObjectID only |

### PDU

| Vendor | Modules | Revision | Source | Status |
| --- | --- | --- | --- | --- |
| Panduit (`.19536.16`) | PANDUIT-PDU-MIB | 2025 | Manual, see above | Pack |
| Panduit G5 (`.19536.10`) | PANDUIT-MIB | 2025-02 | LibreNMS | Pack |
| Raritan PX2/PX3 | PDU2-MIB | 2024-10 | LibreNMS | Pack |
| Vertiv Geist | VERTIV-V5-MIB | 2020-07 | LibreNMS | Pack |
| APC | PowerNet-MIB (rPDU2) | — | LibreNMS | Pack: `apc_pdu` |
| Eaton | EATON-OIDS, EATON-EPDU-MIB, EATON-SENSOR-MIB | 2018–2023 | LibreNMS | Pack: `eaton_pdu` uses EATON-EPDU-MIB (probes included); EATON-SENSOR-MIB unused |
| Vertiv Liebert (MPH2) | LIEBERT-GP-REGISTRATION-MIB, LIEBERT-GP-PDU-MIB | 2008–2018 | LibreNMS | Pack: `vertiv_liebert_pdu` |

### UPS

| Vendor | Modules | Revision | Source | Status |
| --- | --- | --- | --- | --- |
| APC | PowerNet-MIB (upsAdv*) | — | LibreNMS | Pack: `apc_ups` |
| Eaton | XUPS-MIB, EATON-EMP-MIB | 2007–2019 | LibreNMS | Pack: `eaton_ups` uses XUPS-MIB; EATON-EMP-MIB unused |
| Vertiv Liebert | LIEBERT-GP-POWER-MIB, LIEBERT-GP-AGENT-MIB, LIEBERT-GP-CONDITIONS-MIB, LIEBERT-GP-SYSTEM-MIB, LIEBERT-GP-ENVIRONMENTAL-MIB | 2008–2015 | LibreNMS | Pack: `vertiv_liebert_ups` uses POWER, AGENT, CONDITIONS and ENVIRONMENTAL |

### Storage

| Vendor | Modules | Revision | Source | Status |
| --- | --- | --- | --- | --- |
| NetApp ONTAP | NETAPP-MIB | 2023-01 | LibreNMS | Pack: `netapp` |
| Dell PowerScale (Isilon) | ISILON-MIB | 2015-09 | LibreNMS | Pack: `powerscale` |
| DDN SFA | SFA-INFO | — | LibreNMS | Pack: `ddn_sfa` |

Sources: [net-snmp](https://github.com/net-snmp/net-snmp/tree/v5.9/mibs), [LibreNMS](https://github.com/librenms/librenms/tree/master/mibs), [librenms-mibs](https://github.com/librenms/librenms-mibs), [netdisco-mibs](https://github.com/netdisco/netdisco-mibs), [HPE](https://downloads.hpe.com/). The exact commits are in `deploy/mibs.lock`.
