#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Asama Inc.

# Fetch the MIBs listed in deploy/mibs.lock into $MIBDIR (default .cache/mibs).
# mibpool does not ship MIBs. Each file comes from its pinned URL and must match the
# recorded sha256. Only deploy/regenerate.sh needs them; the exporter does not.
#
# Manual MIBs (no public URL) are copied from $MIB_LOCAL_DIR when present. See docs/MIBS.md.
set -euo pipefail

DEP="$(cd "$(dirname "$0")/.." && pwd)"
ROOT="$(cd "$DEP/.." && pwd)"
LOCK="${MIB_LOCK:-$DEP/mibs.lock}"
MIBDIR="${MIBDIR:-$ROOT/.cache/mibs}"
MIB_LOCAL_DIR="${MIB_LOCAL_DIR:-$ROOT/mibs-local}"

mkdir -p "$MIBDIR"

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

# fetch_verified <dest> <url> <sha256>
fetch_verified() {
  local dest="$1" url="$2" want="$3" tmp got
  tmp="$(mktemp "$MIBDIR/.fetch.XXXXXX")"
  if ! curl -fsSL --retry 3 --retry-delay 2 -H "user-agent: mibpool/mib-downloader" -o "$tmp" "$url"; then
    rm -f "$tmp"
    echo "ERROR: download failed: $url" >&2
    return 1
  fi
  got="$(sha256 "$tmp")"
  if [[ "$got" != "$want" ]]; then
    rm -f "$tmp"
    echo "ERROR: sha256 mismatch for $url" >&2
    echo "  want $want" >&2
    echo "  got  $got" >&2
    return 1
  fi
  mv "$tmp" "$dest"
}

fetched=0 kept=0 manual_missing=()
stamp_dir="$MIBDIR/.archives"
mkdir -p "$stamp_dir"

while read -r name want url extra; do
  [[ -z "${name:-}" || "$name" == \#* ]] && continue

  if [[ "$url" == "manual" ]]; then
    if [[ -f "$MIB_LOCAL_DIR/$name" ]]; then
      cp "$MIB_LOCAL_DIR/$name" "$MIBDIR/$name"
      kept=$((kept + 1))
    elif [[ -f "$MIBDIR/$name" ]]; then
      kept=$((kept + 1))
    else
      manual_missing+=("$name")
    fi
    continue
  fi

  if [[ "$extra" == extract=* ]]; then
    # Archive: the stamp records the sha256 of the archive the files came from.
    local_glob="${extra#extract=}"
    stamp="$stamp_dir/$name.sha256"
    if [[ -f "$stamp" && "$(cat "$stamp")" == "$want" ]]; then
      kept=$((kept + 1))
      continue
    fi
    tmpdir="$(mktemp -d)"
    fetch_verified "$tmpdir/$name" "$url" "$want"
    tar -xf "$tmpdir/$name" -C "$tmpdir"
    find "$tmpdir" -type f -name "$local_glob" -exec mv {} "$MIBDIR"/ \;
    rm -rf "$tmpdir"
    echo "$want" > "$stamp"
    fetched=$((fetched + 1))
    continue
  fi

  if [[ -f "$MIBDIR/$name" && "$(sha256 "$MIBDIR/$name")" == "$want" ]]; then
    kept=$((kept + 1))
    continue
  fi
  fetch_verified "$MIBDIR/$name" "$url" "$want"
  fetched=$((fetched + 1))
done < "$LOCK"

echo "MIB dir ready: $MIBDIR ($fetched fetched, $kept already current)"

if ((${#manual_missing[@]})); then
  echo "WARN: manual MIBs missing. Generators that need them will keep their committed output." >&2
  for m in "${manual_missing[@]}"; do
    echo "  $m: place it in $MIB_LOCAL_DIR/ (docs/MIBS.md says where to get it)" >&2
  done
fi
