# Contributing to mibpool

Thank you for helping. This page covers what you need to open a good pull request. How vendor packs are laid out, and how to add one, is in the [README](README.md#extending-vendors) and [docs/servers/snmp-canonical-metrics.md](docs/servers/snmp-canonical-metrics.md).

By taking part you agree to follow the [Code of Conduct](CODE_OF_CONDUCT.md).

## Ways to contribute

- **Report a bug or a wrong metric.** Say which vendor, model and firmware, and which module (`inventory`, `telemetry`). Attach the relevant raw lines (`normalize=false`) when you can, after replacing serials, MACs, host names and addresses. Do not paste credentials or unsanitized scrapes.
- **Report a vulnerability, or a fixture that still holds an identifier that should have been removed.** Do not open an issue. Follow [SECURITY.md](SECURITY.md).
- **Ask for a vendor or model.** Open an issue with the device's `sysObjectID` and the MIBs it supports.
- **Send a change.** Fix a mapping, add a vendor pack or a model overlay, improve the docs, or add a test.

For a large change, open an issue first so a maintainer can say whether it fits before you write it.

## Set up

```bash
git clone --recurse-submodules <repository-url>
cd mibpool
go test ./...
```

The submodules are `fixtures` (the test corpus, see "Fixtures" below) and `snmp-replay` (a replay agent for snmpwalk output and snmpsim recordings). snmp_exporter, which mibpool builds on, is a Go module dependency pinned in `go.mod`. Tests that need the corpus skip when `fixtures` is missing.

## Check your change

CI runs these. Run them before you push:

```bash
gofmt -l cmd internal tools
go vet ./...
go test ./...
go run ./tools/check-fixture-leaks
```

If your change touches a normalize pack, regenerate the canonical fixtures with `go run ./tools/gen-testdata -all` and review the diff in `fixtures/`. Two rules matter:

- **Never edit a canonical `*.prom` fixture by hand.** Regenerate it. If the output is wrong, fix the pack and regenerate.
- **A change to a shared metric definition must leave every other vendor's output unchanged,** or the pull request explains each difference.

## Where the code goes

- A vendor- or model-specific mapping goes in that vendor's pack under `deploy/normalize/classes/<class>/vendors/<id>/`, or in a model overlay. It does not go in the engine under `internal/normalize`.
- A new SNMP walk goes in `deploy/generators/`. Regenerate with `./deploy/regenerate.sh`; do not edit `deploy/generated/` or `deploy/snmp_*.yml` by hand.
- Do not bump the snmp_exporter version in `go.mod` in a drive-by. It changes the generator too; ask a maintainer first.

## Fixtures

`fixtures/` is a submodule: the [mibpool-fixtures](https://github.com/asama-ai-labs/mibpool-fixtures) repository. It is dedicated under CC0 1.0, and its `NOTICE.md` says which rights stay with the vendors.

A change to the corpus is two pull requests: one to `mibpool-fixtures` with the files, and one here that moves the `fixtures` pointer. Every capture must be sanitized before it leaves your machine. Follow [docs/FIXTURES.md](docs/FIXTURES.md) step by step: capture, sanitize, run the release check, review, and only then commit. A pull request that only changes a pack can prove it with a unit test that builds a small synthetic payload instead.

## Commits and pull requests

- Write the subject in the imperative, under about 72 characters. Say what the change does.
- Keep a pull request to one concern. Explain why in the description.
- Add or update a test with the change.
- Add a line under "Unreleased" in [CHANGELOG.md](CHANGELOG.md) for anything a user would notice: a changed metric or label, a new vendor, or a fix.
- New source files start with the SPDX header the neighboring files use.

## Sign your commits (DCO)

Every commit needs a `Signed-off-by` line. It says you wrote the change, or have the right to submit it, under the project's Apache-2.0 license. Add it with:

```bash
git commit -s
```

The line must use your real name and an email you can be reached at:

```text
Signed-off-by: Your Name <you@example.com>
```

The full text you certify is the [Developer Certificate of Origin 1.1](https://developercertificate.org/). The DCO workflow fails a pull request when any commit lacks the line. To fix a missing one, run `git commit --amend -s`, or `git rebase --signoff` for several commits.

## Review

A maintainer reviews every pull request. A change merges when a maintainer approves it and CI passes. Who the maintainers are is in [MAINTAINERS.md](MAINTAINERS.md).

## License

mibpool is licensed under the [Apache License 2.0](LICENSE). A contribution is made under the same license.
