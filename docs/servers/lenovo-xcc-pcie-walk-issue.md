# Lenovo XCC — PCIe SNMP walk agent crash

Operational issue on ThinkSystem XCC firmware when walking the **`adapterGenericTable`** under the proprietary Lenovo enterprise MIB.

| Field | Value |
| --- | --- |
| Lab host | ThinkSystem SR630 V2 (ThinkSystem SR630 V2, XCC `AFBT30P 2.93`) |
| SNMP auth | v3 `NoAuthNoPriv`, user `<user>` |
| First confirmed | 2026-07-16 |
| Re-confirmed | 2026-07-16 (after multiple BMC restarts) |

Related: [lenovo-xcc-snmp-inventory.md](lenovo-xcc-snmp-inventory.md).

---

## Summary

Walking **`1.3.6.1.4.1.19046.11.1.1.14.2.1`** (`adapterGenericTable`) causes the XCC SNMP agent to return **`genError`**, then **unregisters the entire `.19046` proprietary MIB**. Until the BMC SNMP agent is restarted, **all** Lenovo hardware walks fail — including inventory, telemetry, PSU, drives, and thermal data.

This is **not** fixed by a successful restart alone: the underlying fragility remains. Restart only **recovers** a crashed agent.

**Do not** include the PCIe walk in default periodic scrapes for Lenovo targets.

---

## What fails

| Walk | OID | Result |
| --- | --- | --- |
| **PCIe table (trigger)** | `.19046.11.1.1.14.2.1` | Partial data (~4 index rows), then **`genError`** |
| **Enterprise root** | `.19046` | Often ends in `genError` when walk reaches PCIe columns |
| **After crash — any `.19046` branch** | e.g. `.5.2.1`, `.11.2.1`, `.12.2.1` | **`No Such Object available on this agent at this OID`** |
| **Exporter inventory / telemetry** | `module=inventory` / `module=telemetry` | **0 or near-0** `snmp_*` metrics (only scrape meta) |

Standard MIBs under `.1.3.6.1.2.1` (system, IF-MIB) may still respond; hardware under `.19046` does not.

---

## Failure sequence (observed 2026-07-16)

1. **Healthy state** — `sysUpTime` low after BMC restart; identity OID returns serial `DUMMY-SN-0145`:

   ```text
   .1.3.6.1.4.1.19046.11.1.1.5.2.1.3.0 = STRING: "DUMMY-SN-0145"
   ```

2. **PCIe walk starts** — first rows of `adapterGenericIndex` return (typically indices 1–4).

3. **Agent errors** — walk aborts:

   ```text
   Error in packet.
   Reason: (genError) A general failure occured
   Failed object: .1.3.6.1.4.1.19046.11.1.1.14.2.1
   ```

4. **MIB gone** — immediate re-probe of identity:

   ```text
   .1.3.6.1.4.1.19046.11.1.1.5.2.1.3.0 = No Such Object available on this agent at this OID
   ```

5. **Exporter impact** — `/snmp?module=inventory` returns empty hardware metrics until recovery.

Earlier captures (2026-07-14 audit) saw ~46 OIDs before `genError` when walking deeper into string columns (e.g. near `.14.2.1.5.9`). On 2026-07-16 re-checks, failure occurred after **~4 rows**. Treat **any** walk of `.14.2.1` as hazardous.

---

## Recovery

1. **Restart XCC SNMP / BMC** (lab: full BMC restart used).
2. Confirm **`sysUpTime`** reset (`snmpget … 1.3.6.1.2.1.1.3.0`).
3. Confirm proprietary MIB is back:

   ```bash
   snmpget -v3 -u <user> -l noAuthNoPriv -On 192.0.2.12 \
     1.3.6.1.4.1.19046.11.1.1.5.2.1.3.0
   ```

4. Re-scrape inventory/telemetry **without** touching `.14`.

There is no in-band “reload MIB” command documented; plan for a maintenance window if PCIe data is required.

---

## Mitigation in this repo

### Generator layout

PCIe is **isolated** from default inventory walks:

| SNMP module | Config | Walks `.14.2.1`? |
| --- | --- | --- |
| `server_lenovo_inventory` | [`server_lenovo.yml`](../../deploy/generators/server_lenovo.yml) | **No** |
| `server_lenovo_telemetry` | [`server_lenovo.yml`](../../deploy/generators/server_lenovo.yml) | **No** |
| `server_lenovo_pcie` | same file, separate module | **Yes** — opt-in only |

### Exporter client modules

| Request | Safe for periodic poll? |
| --- | --- |
| `module=inventory` | **Yes** |
| `module=telemetry` | **Yes** |
| `module=pcie` | **No** — on-demand only; expect possible agent crash |

Normalize mapping for `snmp_server_network_adapter_info` is wired on **`module=pcie`** only ([`deploy/normalize/classes/server/vendors/lenovo/inventory.yaml`](../../deploy/normalize/classes/server/vendors/lenovo/inventory.yaml)).

### Test / fixture scripts

[`scripts/scrape-fixtures.sh`](../../scripts/scrape-fixtures.sh) treats Lenovo `pcie.prom` as **optional** and does not fail the script if empty. **Do not** run `module=pcie` against production Lenovo fleets on the same schedule as inventory/telemetry.

---

## Safe vs unsafe commands

```bash
# SAFE — standard branches (after agent is healthy)
snmpwalk -v3 -u <user> -l noAuthNoPriv -On 192.0.2.12 1.3.6.1.4.1.19046.11.1.1.5.2.1
snmpwalk -v3 -u <user> -l noAuthNoPriv -On 192.0.2.12 1.3.6.1.4.1.19046.11.1.1.11.2.1

# UNSAFE — triggers agent crash on lab SR630 V2
snmpwalk -v3 -u <user> -l noAuthNoPriv -On 192.0.2.12 1.3.6.1.4.1.19046.11.1.1.14.2.1
snmpwalk -v3 -u <user> -l noAuthNoPriv -On 192.0.2.12 1.3.6.1.4.1.19046

# Exporter — safe
curl 'http://127.0.0.1:9117/snmp?target=192.0.2.12&module=inventory&auth=v3'

# Exporter — unsafe (may crash agent)
curl 'http://127.0.0.1:9117/snmp?target=192.0.2.12&module=pcie&auth=v3'
```

---

## Monitoring / alerting hints

Symptoms that the proprietary MIB is down:

- Sudden drop to **zero** Lenovo `snmp_*` metrics across inventory and telemetry jobs.
- `snmp_scrape_pdus_returned` near zero while target is reachable.
- `snmpget` on `.19046.11.1.1.5.2.1.3.0` returns **No Such Object** but `1.3.6.1.2.1.1.3.0` still works.

Correlate with recent **`module=pcie`** scrapes or manual `.14` walks before declaring an XCC hardware fault.

---

## Alternatives for host NIC inventory

| Source | Notes |
| --- | --- |
| **Redfish** | Preferred for adapter model, MAC, link state on Lenovo when SNMP PCIe is unsafe |
| **Inventory events / VPD** | Partial adapter names from config-event history (`.5.18`) — no MAC |
| **`module=pcie`** | Last resort; schedule in maintenance window; expect possible BMC SNMP restart |

---

## Distinction from RAID deferral

RAID tables (`raidControllerTable` at **`.13.1.2.1`**) return **`No Such Object`** on this SR630 V2 lab host — they are **not implemented**, not crashed. That is separate from the PCIe **`genError`** crash documented here.

---

## Change log

| Date | Event |
| --- | --- |
| 2026-07-14 | Initial audit: `genError` at end of PCIe walk; ~46 OIDs before failure |
| 2026-07-16 | PCIe walk dropped entire `.19046` MIB; exporter 0 PDUs until BMC restart |
| 2026-07-16 | Post-restart: standard walks OK; PCIe re-probe failed again after ~4 rows |
| 2026-07-16 | Documented in this runbook; `server_lenovo_pcie` remains opt-in |
