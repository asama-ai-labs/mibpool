# Changelog

All notable changes to mibpool are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project aims to follow [Semantic Versioning](https://semver.org/). Renaming or removing a canonical `snmp_*` metric or label, or a flag or query parameter, is a breaking change.

## [Unreleased]

### Added
- `tools/sanitize-fixtures` replaces serials, service tags, PPIDs, MAC and SAS addresses, UUIDs, host names, addresses, locations and port aliases in fixtures with placeholders that keep their shape, and moves Dell event times to UTC. `tools/check-fixture-leaks` is the release check. See `docs/FIXTURES.md`.
- `tools/gen-testdata -all` regenerates every canonical fixture. The golden test now covers every fixture, not three.
- `scripts/scrape-fixtures.sh` captures, sanitizes and regenerates fixtures from a running mibpool.

### Changed
- The fixtures are sanitized. Tests compare against placeholders instead of lab serials and MACs.
