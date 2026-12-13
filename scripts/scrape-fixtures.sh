#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Asama Inc.
#
# Capture fixtures from a running mibpool, sanitize them and regenerate the
# canonical files. See docs/FIXTURES.md before you use it.
#
#   scripts/scrape-fixtures.sh <targets-file>
#
# The targets file has one device per line, "<class>:<vendor>:<target>:<model>",
# where <vendor> is the vendor pack mibpool should use, for example
# "server:dell:192.0.2.10:PowerEdge R740" or "switch:dell_os10:192.0.2.20:S4148T-ON".
# It names real devices: keep it outside every repository. mibpool must have
# the auth profile for each target in its targets file.
#
# Environment:
#   MIBPOOL_URL               mibpool base URL (default http://127.0.0.1:9116)
#   MIBPOOL_SANITIZE_STATE    sanitizer state directory, outside every git work tree
#   MIBPOOL_FIXTURES          fixtures checkout to write into (default ./fixtures)
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TARGETS="${1:?usage: $0 <targets-file>}"
MIBPOOL_URL="${MIBPOOL_URL:-http://127.0.0.1:9116}"
FIXTURES="$(cd "${MIBPOOL_FIXTURES:-$ROOT/fixtures}" && pwd)"
TESTDATA="$FIXTURES/testdata"

case "$(cd "$(dirname "$TARGETS")" && pwd)" in
  "$ROOT"*) echo "ERROR: keep $TARGETS outside the repository" >&2; exit 2 ;;
esac

slug() {
  echo "$1" | tr '[:upper:]' '[:lower:]' | sed -E 's/ \([^)]*\)//g; s/[^a-z0-9]+/-/g; s/^-|-$//g'
}

# fetch <url> <out> [optional]: full inventory walks take minutes on some BMCs.
fetch() {
  local url="$1" out="$2" optional="${3:-}"
  mkdir -p "$(dirname "$out")"
  if ! curl -fsS -m 600 "$url" -o "$out" || [[ ! -s "$out" ]]; then
    rm -f "$out"
    if [[ -n "$optional" ]]; then
      echo "warn: no data for $(basename "$(dirname "$out")")/$(basename "$out") (optional)" >&2
      return 0
    fi
    echo "ERROR: scrape failed for $(basename "$(dirname "$out")")/$(basename "$out")" >&2
    return 1
  fi
  # Timing series change on every scrape.
  grep -a -v -E '^(# (HELP|TYPE) )?(snmp_scrape_|mibpool_request_duration_seconds)' "$out" > "$out.tmp" || true
  mv "$out.tmp" "$out"
}

while IFS=: read -r class vendor target model; do
  [[ -z "${class// }" || "$class" == \#* ]] && continue
  dir="$TESTDATA/$class/$(slug "${vendor//_/-}")-$(slug "$model")"
  echo "Capturing $class $vendor $model"
  for module in inventory telemetry; do
    fetch "$MIBPOOL_URL/snmp?target=$target&module=$module&normalize=false&vendor=$vendor" "$dir/$module.raw.prom"
  done
  if [[ "$vendor" == lenovo ]]; then
    # Opt-in: module=pcie can hang the XCC SNMP agent (docs/servers/lenovo-xcc-pcie-walk-issue.md).
    fetch "$MIBPOOL_URL/snmp?target=$target&module=pcie" "$dir/pcie.prom" optional
  fi
done < "$TARGETS"

cd "$ROOT"
go run ./tools/sanitize-fixtures "$TESTDATA" snmp-replay/walks
go run ./tools/gen-testdata -all -testdata "$TESTDATA"
go run ./tools/check-fixture-leaks "$TESTDATA" snmp-replay/walks
echo "Done. Review the capture as docs/FIXTURES.md describes before you commit anything."
