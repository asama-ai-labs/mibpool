#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Asama Inc.

"""Copy HPE PSU metric definitions from snmp_telemetry.yml into server_hp_inventory."""
from pathlib import Path
import re

root = Path(__file__).resolve().parents[1]
tel = (root / "snmp_telemetry.yml").read_text()
inv = (root / "snmp_inventory.yml").read_text()

walk_oid = "1.3.6.1.4.1.232.6.2.9"
if walk_oid not in inv.split("server_hp_inventory:")[1].split("server_lenovo_inventory:")[0]:
    inv = inv.replace(
        "  server_hp_inventory:\n    walk:\n",
        f"  server_hp_inventory:\n    walk:\n    - {walk_oid}\n",
        1,
    )

# Extract hp_telemetry module block metrics for PSU
m = re.search(
    r"  server_hp_telemetry:\n.*?    walk:.*?\n    metrics:\n(?P<body>.*?)(?=\n  [^ \n]|\Z)",
    tel,
    re.S,
)
if not m:
    raise SystemExit("server_hp_telemetry block not found")
metrics_block = m.group("body")
psu_metrics = []
for chunk in metrics_block.split("\n    - name: "):
    if not chunk.strip():
        continue
    name = chunk.split("\n", 1)[0]
    if name.startswith("cpqHeFltTolPowerSupply"):
        psu_metrics.append("    - name: " + chunk.rstrip())

if not psu_metrics:
    raise SystemExit("no PSU metrics found")

hp_inv_start = inv.index("  server_hp_inventory:")
hp_inv_end = inv.index("  server_lenovo_inventory:", hp_inv_start)
hp_section = inv[hp_inv_start:hp_inv_end]
if "cpqHeFltTolPowerSupplyChassis" not in hp_section:
    hp_section = hp_section.rstrip() + "\n" + "\n".join(psu_metrics) + "\n"
    inv = inv[:hp_inv_start] + hp_section + inv[hp_inv_end:]

(root / "snmp_inventory.yml").write_text(inv)
print(f"patched snmp_inventory.yml with {len(psu_metrics)} PSU metrics")
