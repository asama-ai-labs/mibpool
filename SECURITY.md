# Security

## Reporting

Report a vulnerability, or a fixture that still contains an identifier that should have been removed, by opening a private security advisory on this repository (Security → Advisories → New draft advisory). Do not file a public issue for either case, and do not quote the value.

The test corpus in `fixtures/` is the [mibpool-fixtures](https://github.com/asama-ai-labs/mibpool-fixtures) submodule, including the PDU walks (`fixtures/pdu/*/snmp.walk`). It comes from lab devices only, with serial numbers, hardware addresses, host names and network addresses replaced before a capture is added. See [docs/FIXTURES.md](docs/FIXTURES.md).

## Threat model

mibpool is an SNMP exporter compatible with snmp_exporter's HTTP interface. A caller sends `GET /snmp?target=<host>&module=<module>`, and mibpool walks that host with the auth profile it resolves for it and returns Prometheus text. It does not authenticate its callers.

Anyone who can reach the listener can therefore:

- **Make mibpool send SNMP requests to a host of their choosing.** There is no allowlist of targets today. A target that is not listed in `targets.yaml` uses `default_auth`.
- **Learn the credentials mibpool would use for that host.** SNMPv2c sends the community string in clear text, so a caller who names a host they control receives the community of `default_auth`, or of the profile the host resolves to. With `credentials.provider: hashicorp` or `onepassword`, a missing per-device secret falls back to the `default` secret and then to the YAML profiles. An SNMPv3 request with authentication carries a hash that can be attacked offline.
- **Load the devices it can reach.** A full inventory walk can take minutes. Lenovo XCC agents can hang on `module=pcie` (see [docs/servers/lenovo-xcc-pcie-walk-issue.md](docs/servers/lenovo-xcc-pcie-walk-issue.md)).

Deploy it accordingly:

- **Restrict who can reach the listener.** mibpool listens on `:9116`, all interfaces, by default. Bind it to loopback or to a management interface (`--web.listen-address=127.0.0.1:9116`), or put it behind a firewall or a reverse proxy that authenticates, and let only your Prometheus or VictoriaMetrics scrapers reach it.
- **Give it no more SNMP access than it needs.** Use read-only communities and SNMPv3 users with a read-only view. Prefer SNMPv3 with `authPriv`.
- **Run one instance per trust boundary.** With Vault or 1Password, give each instance its own token, scoped read-only to its own path. See [docs/credentials/hashicorp-vault.md](docs/credentials/hashicorp-vault.md).
- **Keep secrets out of the image and out of `targets.yaml` when you can.** Mount `targets.yaml` read-only, and pass `VAULT_TOKEN` or `OP_SERVICE_ACCOUNT_TOKEN` through the environment.

The `hostname` and `serialnumber` query parameters can appear in a Vault path template or a 1Password item template. Each must be a single path segment: mibpool rejects `/` and `..` before it calls the secret store.

## Supported versions

Security fixes go into the latest release.
