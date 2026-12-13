#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Asama Inc.

"""Copy Lenovo PSU metric definitions from snmp_telemetry.yml into server_lenovo_inventory."""
from pathlib import Path
import re

root = Path(__file__).resolve().parents[1]
tel = (root / "snmp_telemetry.yml").read_text()
inv = (root / "snmp_inventory.yml").read_text()

walk_oid = "1.3.6.1.4.1.19046.11.1.1.11.2.1"
walk_entry = f"    - {walk_oid}\n"

start = inv.index("  server_lenovo_inventory:")
end = inv.index("  server_lenovo_pcie:", start)
section = inv[start:end]

walk_added = False
if walk_entry not in section:
    inv = inv.replace(
        "    - 1.3.6.1.4.1.19046.11.1.1.8.2.1\n",
        f"    - 1.3.6.1.4.1.19046.11.1.1.8.2.1\n    - {walk_oid}\n",
        1,
    )
    walk_added = True
    start = inv.index("  server_lenovo_inventory:")
    end = inv.index("  server_lenovo_pcie:", start)
    section = inv[start:end]

m = re.search(
    r"  server_lenovo_telemetry:\n.*?    walk:.*?\n    metrics:\n(?P<body>.*?)(?=\n  [A-Za-z0-9_]+:\n|\Z)",
    tel,
    re.S,
)
if not m:
    raise SystemExit("server_lenovo_telemetry block not found")

psu_names = {
    "powerIndex",
    "powerFruName",
    "powerPartNumber",
    "powerFRUNumber",
    "powerFRUSerialNumber",
    "powerHealthStatus",
}
psu_metrics = []
for chunk in m.group("body").split("\n    - name: "):
    if not chunk.strip():
        continue
    name = chunk.split("\n", 1)[0]
    if name in psu_names:
        psu_metrics.append("    - name: " + chunk.rstrip())

if len(psu_metrics) != len(psu_names):
    raise SystemExit(f"expected {len(psu_names)} PSU metrics, got {len(psu_metrics)}")

psu_added = False
if "powerFruName" not in section:
    section = section.rstrip() + "\n" + "\n".join(psu_metrics) + "\n"
    inv = inv[:start] + section + inv[end:]
    psu_added = True

if walk_added or psu_added:
    (root / "snmp_inventory.yml").write_text(inv)
    if psu_added and walk_added:
        print(
            f"patched snmp_inventory.yml with Lenovo PSU walk OID and "
            f"{len(psu_metrics)} metrics"
        )
    elif psu_added:
        print(f"patched snmp_inventory.yml with {len(psu_metrics)} Lenovo PSU metrics")
    else:
        print(f"patched snmp_inventory.yml with Lenovo PSU walk OID {walk_oid}")
else:
    print("Lenovo PSU inventory already present in snmp_inventory.yml")
