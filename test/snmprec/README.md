# Public recording smoke test

`smoke.sh` replays public SNMP recordings of devices we do not own through the [snmp-replay](../../snmp-replay) simulator and mibpool, and checks what the packs extract from each one. It complements the golden fixtures in `fixtures/` rather than replacing them:

| | `fixtures/` | `test/snmprec/` |
|---|---|---|
| Source | Full captures of our lab devices, sanitized | [LibreNMS test recordings](https://github.com/librenms/librenms/tree/master/tests/snmpsim) |
| Coverage | Every OID our generators walk | Only the OIDs LibreNMS polls; tables can be missing |
| Check | Exact normalized output (golden files) | Module chosen, and series count per metric |
| In the repo | Yes (Apache-2.0) | No: fetched by `fetch.sh`, pinned by sha256 |

The recordings are GPL-3.0 test data of the LibreNMS project. They are downloaded to `.cache/snmprec/` (gitignored) and never committed, shipped or baked into the image. `expect/` holds only metric names and counts derived from them.

## Run

```bash
git submodule update --init snmp-replay
test/snmprec/smoke.sh                  # all recordings
test/snmprec/smoke.sh junos_qfx5100    # some
```

A recording fails when mibpool errors, a label carries a control character, or the summary differs from `expect/<name>.txt`. The diff is printed.

## After a pack change

When a change is meant to alter what a recording yields, regenerate and review the expect files with the pack change:

```bash
test/snmprec/smoke.sh --update
git diff test/snmprec/expect
```

## Add a recording

1. Find a recording for the device under `tests/snmpsim/` in LibreNMS (or another public source with a stable URL).
2. Append `<file> <sha256> <url>` to `snmprec.lock`, using the same pinned commit as the other lines.
3. Run `test/snmprec/smoke.sh --update <name>` and check `expect/<name>.txt` by hand: right module, and the metrics you would expect from that device.

## Environment

| Variable | Default |
|---|---|
| `SNMPREC_CACHE` | `.cache/snmprec` |
| `SNMPREC_BASE_PORT` | `24001` (one UDP port per recording) |
| `SNMPREC_HTTP_PORT` | `29116` (mibpool) |
