#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Asama Inc.

# Fetch the recordings listed in test/snmprec/snmprec.lock into $SNMPREC_CACHE
# (default .cache/snmprec). Each file must match its sha256. Files already in the
# cache with the right hash are kept; files not in the lock are removed so the
# simulator serves exactly the locked set.
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$HERE/../.." && pwd)"
LOCK="${SNMPREC_LOCK:-$HERE/snmprec.lock}"
CACHE="${SNMPREC_CACHE:-$ROOT/.cache/snmprec}"

mkdir -p "$CACHE"

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

fetched=0 kept=0
wanted=" "
while read -r name want url _; do
  [[ -z "${name:-}" || "$name" == \#* ]] && continue
  wanted="$wanted$name "
  dest="$CACHE/$name"
  if [[ -f "$dest" && "$(sha256 "$dest")" == "$want" ]]; then
    kept=$((kept + 1))
    continue
  fi
  tmp="$(mktemp "$CACHE/.fetch.XXXXXX")"
  if ! curl -fsSL --retry 3 --retry-delay 2 -H "user-agent: mibpool/snmprec-fetch" -o "$tmp" "$url"; then
    rm -f "$tmp"
    echo "ERROR: download failed: $url" >&2
    exit 1
  fi
  got="$(sha256 "$tmp")"
  if [[ "$got" != "$want" ]]; then
    rm -f "$tmp"
    echo "ERROR: sha256 mismatch for $name" >&2
    echo "  want $want" >&2
    echo "  got  $got" >&2
    exit 1
  fi
  mv "$tmp" "$dest"
  fetched=$((fetched + 1))
done < "$LOCK"

removed=0
for f in "$CACHE"/*; do
  [[ -e "$f" ]] || continue
  base="$(basename "$f")"
  if [[ "$wanted" != *" $base "* ]]; then
    rm -f "$f"
    removed=$((removed + 1))
  fi
done

echo "snmprec cache ready: $CACHE ($fetched fetched, $kept already current, $removed removed)"
