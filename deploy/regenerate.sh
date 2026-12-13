#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Asama Inc.

# Regenerate deploy/generated/*.yml from deploy/generators/*.yml with the
# snmp_exporter generator, then merge them into deploy/snmp_{telemetry,inventory}.yml.
#
# The generator runs from the official image, at the snmp_exporter version
# go.mod requires. Without docker, set SNMP_GENERATOR to a generator binary
# (it needs net-snmp; see the snmp_exporter generator README).
set -euo pipefail
DEP="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$DEP/.." && pwd)"
HELP_PATCH="$DEP/scripts/patch_snmp_help.py"
SNMP_EXPORTER_VERSION="$(awk '$1 == "github.com/prometheus/snmp_exporter" { print $2 }' "$ROOT/go.mod")"
GENERATOR_IMAGE="${GENERATOR_IMAGE:-quay.io/prometheus/snmp-generator:${SNMP_EXPORTER_VERSION}}"
export MIBDIR="${MIBDIR:-$ROOT/.cache/mibs}"
"$DEP/scripts/download_mibs.sh"
for g in "$DEP"/generators/server_*.yml "$DEP"/generators/switch_*.yml "$DEP"/generators/pdu_*.yml "$DEP"/generators/ups_*.yml "$DEP"/generators/storage_*.yml; do
  [[ -f "$g" ]] || continue
  name=$(basename "$g" .yml)
  # A generator that needs a MIB with no public download declares it with
  # "# requires-manual-mib: <file>". Without that file, keep the committed output.
  skip=""
  while read -r need; do
    if [[ -n "$need" && ! -f "$MIBDIR/$need" ]]; then skip="$need"; fi
  done < <(sed -n 's/^# requires-manual-mib:[[:space:]]*//p' "$g")
  if [[ -n "$skip" ]]; then
    echo "SKIP $name: manual MIB $skip missing, keeping deploy/generated/${name}.yml (see docs/MIBS.md)" >&2
    continue
  fi
  echo "Generating $name from $(basename "$g")"
  if [[ -n "${SNMP_GENERATOR:-}" ]]; then
    "$SNMP_GENERATOR" --no-fail-on-parse-errors generate \
      -m "$MIBDIR" -g "$g" -o "$DEP/generated/${name}.yml"
  elif command -v docker >/dev/null 2>&1; then
    docker run --rm --user "$(id -u):$(id -g)" \
      -v "$MIBDIR:/opt/mibs:ro" -v "$DEP/generators:/opt/generators:ro" -v "$DEP/generated:/out" \
      "$GENERATOR_IMAGE" --no-fail-on-parse-errors generate \
      -m /opt/mibs -g "/opt/generators/${name}.yml" -o "/out/${name}.yml"
  else
    echo "ERROR: needs docker, or SNMP_GENERATOR set to a generator binary" >&2
    exit 1
  fi
  python3 "$HELP_PATCH" "$DEP/generated/${name}.yml"
done
cd "$DEP"
python3 <<'PY'
from pathlib import Path
import yaml
gen = Path('generated')

def write(path, modules):
    Path(path).write_text(
        "# WARNING: Auto-generated merged snmp_exporter config\n"
        "# Auth profiles are loaded from --targets.file, not this file.\n"
        + yaml.safe_dump({'modules': modules}, sort_keys=False)
    )
    print('wrote', path, 'modules', list(modules))

paths = []
for prefix in ('server_', 'switch_', 'pdu_', 'ups_', 'storage_'):
    paths.extend(sorted(gen.glob(prefix + '*.yml')))

tel, inv = {}, {}
for path in paths:
    sc = yaml.safe_load(path.read_text()) or {}
    for name, mod in (sc.get('modules') or {}).items():
        if 'telemetry' in name:
            tel[name] = mod
        else:
            # inventory, and server_lenovo_pcie
            inv[name] = mod

write('snmp_telemetry.yml', tel)
write('snmp_inventory.yml', inv)
PY
python3 "$DEP/scripts/patch_hp_psu_inventory.py"
python3 "$DEP/scripts/patch_lenovo_psu_inventory.py"
echo "Done. Restart exporters with: docker compose -f deploy/docker-compose.yml up -d --build"
