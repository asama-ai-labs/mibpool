## What and why

<!-- What does this change do, and why? Link the issue it closes. -->

## Checklist

- [ ] Every commit is signed off (`git commit -s`). See [CONTRIBUTING.md](../CONTRIBUTING.md).
- [ ] `gofmt`, `go vet` and `go test ./...` pass.
- [ ] A vendor- or model-specific mapping is in that vendor's pack or a model overlay, not in `internal/normalize`.
- [ ] If a pack changed: I regenerated the canonical fixtures with `go run ./tools/gen-testdata -all` and did not edit a `.prom` file by hand.
- [ ] If I added or changed fixtures: they come from a lab or test device, I followed [docs/FIXTURES.md](../docs/FIXTURES.md), `go run ./tools/check-fixture-leaks` prints `0 finding(s)`, and the `fixtures` pointer here matches my pull request in mibpool-fixtures.
- [ ] I added or updated a test.
- [ ] I added a line to `CHANGELOG.md` under "Unreleased" for anything a user would notice.

## Fixtures affected

<!-- Which vendor/model outputs changed, and why each difference is expected. -->
