# Changelog

All notable changes to mibpool are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project aims to follow [Semantic Versioning](https://semver.org/). Renaming or removing a canonical `snmp_*` metric or label, or a flag or query parameter, is a breaking change.

## [Unreleased]

## [1.0.0] - 2026-12-13

First public release.

### Added
- A single binary that wraps [prometheus/snmp_exporter](https://github.com/prometheus/snmp_exporter) v0.30.1 and normalizes raw MIB metrics to stable canonical names, `snmp_{server|switch|pdu|ups|storage}_*`, through YAML packs under `deploy/normalize/`.
- Vendor packs. Servers: Dell iDRAC, HPE iLO, Lenovo XCC, Supermicro (experimental), and a generic ENTITY-SENSOR fallback. Switches: Dell OS10, Cisco NX-OS and IOS-XE, Juniper Junos, Arista EOS, NVIDIA, and a generic fallback. PDUs: Panduit (two families), Raritan PX, Vertiv Geist, APC, Eaton, Vertiv Liebert. UPS: APC, Eaton, Vertiv Liebert, and a generic UPS-MIB fallback. Storage: NetApp ONTAP, Dell PowerScale, DDN SFA. The README says how far each pack has been checked: against lab hardware, against public recordings, or from the MIB only.
- Per-host auth profiles in `targets.yaml`, and credentials from the YAML file, 1Password, or a HashiCorp Vault KV mount.
- `tools/sanitize-fixtures` replaces serials, service tags, PPIDs, MAC and SAS addresses, UUIDs, host names, addresses, locations and port aliases in fixtures with placeholders that keep their shape, and moves Dell event times to UTC. `tools/check-fixture-leaks` is the release check. See `docs/FIXTURES.md`.
- `tools/gen-testdata -all` regenerates every canonical fixture. The golden test covers every fixture.
- `scripts/scrape-fixtures.sh` captures, sanitizes and regenerates fixtures from a running mibpool.
- `snmp-replay`, a submodule that replays snmpwalk output or snmpsim recordings as a read-only SNMP agent. `test/snmprec/smoke.sh` checks the packs against pinned public recordings.
- `deploy/mibs.lock` and `deploy/scripts/download_mibs.sh` fetch the vendor MIBs, which are not shipped in the repository.
- A container image, `ghcr.io/asama-ai-labs/mibpool:<version>-snmp<snmp_exporter version>`.
