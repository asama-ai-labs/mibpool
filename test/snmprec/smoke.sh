#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Asama Inc.

# Replay the recordings in test/snmprec/snmprec.lock through snmp-replay and mibpool
# and compare each one against test/snmprec/expect/<name>.txt: the snmp_exporter
# module mibpool picked, and how many series each normalized metric has.
#
#   test/snmprec/smoke.sh                 check every recording
#   test/snmprec/smoke.sh nxos_n3k-3064pq check some (names without .snmprec)
#   test/snmprec/smoke.sh --update [...]  rewrite expect/ from the current output
#
# A recording also fails when mibpool errors or a label holds a control
# character. A device that no pack claims is summarized as "unsupported <module>",
# so negative cases (devices that must stay unclaimed) are pinned the same way. Needs go, curl and the snmp-replay submodule.
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$HERE/../.." && pwd)"
CACHE="${SNMPREC_CACHE:-$ROOT/.cache/snmprec}"
EXPECT="$HERE/expect"
BASE_PORT="${SNMPREC_BASE_PORT:-24001}"
HTTP_PORT="${SNMPREC_HTTP_PORT:-29116}"

update=0
only=" "
for arg in "$@"; do
  case "$arg" in
    --update) update=1 ;;
    -*) echo "unknown flag $arg" >&2; exit 2 ;;
    *) only="$only${arg%.snmprec} " ;;
  esac
done

if [[ ! -f "$ROOT/snmp-replay/go.mod" ]]; then
  echo "ERROR: snmp-replay submodule missing: git submodule update --init snmp-replay" >&2
  exit 1
fi

"$HERE/fetch.sh"

WORK="$(mktemp -d)"
pids=""
cleanup() {
  for p in $pids; do
    kill "$p" 2>/dev/null || true
    wait "$p" 2>/dev/null || true
  done
  rm -rf "$WORK"
}
trap cleanup EXIT

(cd "$ROOT" && go build -o "$WORK/mibpool" ./cmd/mibpool)
(cd "$ROOT/snmp-replay" && go build -o "$WORK/sim" .)

cat > "$WORK/targets.yaml" <<'EOF'
default_auth: v2
auths:
  v2:
    community: public
    security_level: noAuthNoPriv
    version: 2
targets: {}
EOF

"$WORK/sim" -data "$CACHE" -host 127.0.0.1 -base-port "$BASE_PORT" -map "$WORK/map" > "$WORK/sim.log" 2>&1 &
pids="$pids $!"
(cd "$ROOT" && exec "$WORK/mibpool" \
  --config.file=deploy/snmp_inventory.yml --config.file=deploy/snmp_telemetry.yml \
  --normalize.dir=deploy/normalize --targets.file="$WORK/targets.yaml" \
  --web.listen-address="127.0.0.1:$HTTP_PORT") > "$WORK/mibpool.log" 2>&1 &
pids="$pids $!"

ready=0
for _ in $(seq 1 120); do
  if [[ -s "$WORK/map" ]] && curl -fs -o /dev/null "http://127.0.0.1:$HTTP_PORT/"; then
    ready=1
    break
  fi
  sleep 0.5
done
if [[ "$ready" != 1 ]]; then
  echo "ERROR: simulator or mibpool did not start" >&2
  cat "$WORK/sim.log" "$WORK/mibpool.log" >&2
  exit 1
fi

# summarize <module> <scrape file>: "module <m> <snmp_module>" plus
# "<m> <metric> <series>" for each normalized metric, sorted.
summarize() {
  awk -v m="$1" '
    /^mibpool_request_duration_seconds\{/ {
      if (match($0, /snmp_module="[^"]*"/)) print "module " m " " substr($0, RSTART + 13, RLENGTH - 14)
      next
    }
    /^#/ || /^snmp_scrape_/ || /^mibpool_/ || /^$/ { next }
    { name = $0; sub(/[{ ].*/, "", name); n[name]++ }
    END { for (k in n) print m " " k " " n[k] }
  ' "$2" | LC_ALL=C sort
}

mkdir -p "$EXPECT"
pass=0 fail=0 updated=0 failed=""
while read -r port name; do
  if [[ "$only" != " " && "$only" != *" $name "* ]]; then
    continue
  fi
  out="$WORK/$name.summary"
  : > "$out"
  problem=""
  for m in inventory telemetry; do
    scrape="$WORK/${name}_$m.prom"
    code="$(curl -s -m 120 -o "$scrape" -w '%{http_code}' "http://127.0.0.1:$HTTP_PORT/snmp?target=127.0.0.1:$port&module=$m" || true)"
    if [[ "$code" != 200 ]]; then
      # A device no pack claims is an expected result for negative cases:
      # it is recorded in the summary and compared like any other line.
      if grep -q 'unsupported sysObjectID' "$scrape" 2>/dev/null; then
        echo "unsupported $m" >> "$out"
      else
        problem="$problem $m scrape failed (HTTP $code);"
      fi
      continue
    fi
    # Any byte below 0x20 other than tab and newline, or DEL, is a bad label value.
    if [[ "$(LC_ALL=C tr -d '\000-\010\013-\037\177' < "$scrape" | wc -c)" != "$(wc -c < "$scrape")" ]]; then
      problem="$problem $m output has control characters;"
    fi
    summarize "$m" "$scrape" >> "$out"
  done
  if [[ "$update" == 1 && -z "$problem" ]]; then
    cp "$out" "$EXPECT/$name.txt"
    updated=$((updated + 1))
    continue
  fi
  if [[ -z "$problem" ]]; then
    if [[ ! -f "$EXPECT/$name.txt" ]]; then
      problem=" no expect/$name.txt (run with --update $name);"
    elif ! diff -u "$EXPECT/$name.txt" "$out" > "$WORK/$name.diff"; then
      problem=" output differs from expect/$name.txt;"
    fi
  fi
  if [[ -n "$problem" ]]; then
    fail=$((fail + 1))
    failed="$failed $name"
    echo "FAIL $name:$problem"
    [[ -f "$WORK/$name.diff" ]] && sed 's/^/    /' "$WORK/$name.diff"
  else
    pass=$((pass + 1))
  fi
done < "$WORK/map"

if [[ "$update" == 1 ]]; then
  echo "updated $updated expect files; $fail recordings failed"
else
  echo "snmprec smoke: $pass passed, $fail failed"
fi
[[ "$fail" == 0 ]]
