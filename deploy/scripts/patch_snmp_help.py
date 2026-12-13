#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 Asama Inc.

"""Patch generated snmp_exporter YAML: clean HELP text and apply enum maps."""

from __future__ import annotations

import re
import sys
from pathlib import Path

import yaml

OID_SUFFIX = re.compile(r"\s*-\s*1\.3\.6\.1(?:\.\d+)+.*$", re.DOTALL)
ENUM_SUFFIX = re.compile(r"\s*\(EnumAsInfo\)\s*$")
OID_PREFIX = re.compile(r"^\d+(?:\.\d+)*\s+")


def load_help_config(path: Path) -> dict:
    if not path.is_file():
        return {"enums": {}, "custom": {}, "patterns": []}
    data = yaml.safe_load(path.read_text()) or {}
    return {
        "enums": data.get("enums") or {},
        "custom": data.get("custom") or {},
        "patterns": data.get("patterns") or [],
    }


def clean_mib_help(text: str) -> str:
    text = text.strip()
    text = OID_SUFFIX.sub("", text)
    text = ENUM_SUFFIX.sub("", text)
    text = OID_PREFIX.sub("", text)
    text = re.sub(r"\s+", " ", text).strip()
    # Drop truncated parentheticals from broken MIB descriptions.
    if text.endswith("(e.g"):
        text = text[:-4].rstrip(" ,;.")
    return text


def enum_help(name: str, spec: dict) -> str:
    desc = spec["description"].strip()
    values = spec.get("values", "").strip()
    if values:
        return f"{desc} Values: {values}."
    return desc


def pattern_help(name: str, patterns: list[dict]) -> str | None:
    for entry in patterns:
        if re.search(entry["regex"], name):
            return entry["description"].strip()
    return None


def patch_metric(name: str, help_text: str, cfg: dict) -> str:
    custom = cfg["custom"]
    enums = cfg["enums"]
    patterns = cfg["patterns"]

    if name in custom:
        return custom[name].strip()

    if name in enums:
        return enum_help(name, enums[name])

    matched = pattern_help(name, patterns)
    if matched:
        return matched

    cleaned = clean_mib_help(help_text)
    return cleaned or name


def patch_file(path: Path, cfg: dict) -> int:
    data = yaml.safe_load(path.read_text())
    changed = 0
    for module in (data.get("modules") or {}).values():
        for metric in module.get("metrics") or []:
            old = metric.get("help") or ""
            new = patch_metric(metric["name"], old, cfg)
            if new != old:
                metric["help"] = new
                changed += 1
    path.write_text(yaml.safe_dump(data, sort_keys=False))
    return changed


def main(argv: list[str]) -> int:
    if len(argv) < 2:
        print(f"usage: {argv[0]} SNMP_YML [SNMP_YML ...]", file=sys.stderr)
        return 1

    repo = Path(__file__).resolve().parents[2]
    cfg_path = repo / "deploy" / "generators" / "help.yml"
    cfg = load_help_config(cfg_path)

    total = 0
    for arg in argv[1:]:
        path = Path(arg)
        n = patch_file(path, cfg)
        print(f"patched {n} help strings in {path.name}")
        total += n
    return 0


if __name__ == "__main__":
    raise SystemExit(main(sys.argv))
