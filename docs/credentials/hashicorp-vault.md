# HashiCorp Vault credentials

mibpool can read SNMP secrets from a HashiCorp Vault KV mount instead of keeping them in `targets.yaml`.
This guide is for the person who sets Vault up and for the person who runs mibpool. For the short
version, see [Credentials](../../README.md#credentials) in the README.

- [What mibpool reads](#what-mibpool-reads)
- [Quick start](#quick-start)
- [Settings](#settings)
- [Set up Vault](#set-up-vault)
- [Tenants and subfolders](#tenants-and-subfolders)
- [Run mibpool](#run-mibpool)
- [What happens at each scrape](#what-happens-at-each-scrape)
- [TLS](#tls)
- [Troubleshooting](#troubleshooting)
- [Try it locally](#try-it-locally)

## What mibpool reads

Vault holds the **secrets**. `targets.yaml` still holds everything else: which SNMP version a device speaks,
the security level, the algorithms, and which profile each device uses.

mibpool reads one Vault secret per device. Which keys it needs depends on the device's profile in
`targets.yaml`:

| Profile in `targets.yaml` | Keys read from the Vault secret |
|---|---|
| `version: 1` or `2` (v1 / v2c) | `community` |
| `version: 3`, `security_level: noAuthNoPriv` | `username` |
| `version: 3`, `security_level: authNoPriv` | `username`, `password` |
| `version: 3`, `security_level: authPriv` | `username`, `password`, `priv_password` |

Extra keys in the secret are ignored, so one secret with all four keys works for any profile. The key
names are configurable (see `fields` below).

`version` here is the SNMP protocol version. It has nothing to do with the Vault KV engine version.

## Quick start

1. In Vault, create a KV mount and one secret per device, named by the device IP (see
   [Set up Vault](#set-up-vault)):

   ```bash
   vault secrets enable -path=snmp -version=2 kv
   vault kv put snmp/10.1.2.3 community=my-community
   vault kv put snmp/10.1.2.4 username=monitor password=auth-pass priv_password=priv-pass
   ```

2. Create a read-only token for that mount (see [Token](#token)).

3. Tell mibpool where Vault is and which mount to use. The token goes in the environment only:

   ```bash
   export VAULT_ADDR=https://vault.example.com:8200
   export VAULT_TOKEN=hvs.xxxxx
   mibpool --credentials.provider=hashicorp --credentials.hashicorp.mount=snmp ...
   ```

   Or in `targets.yaml`:

   ```yaml
   credentials:
     provider: hashicorp
     hashicorp:
       mount: snmp
   ```

The profiles in `targets.yaml` no longer need `community`, `username`, `password` or `priv_password`.
For example, a v3 profile that takes its secrets from Vault:

```yaml
auths:
  v3:
    version: 3
    security_level: authPriv
    auth_protocol: SHA
    priv_protocol: AES
```

## Settings

Order of precedence, lowest to highest: built-in default, environment variable, `targets.yaml`, command-line flag.

| `targets.yaml` key (under `credentials.hashicorp`) | Flag (`--credentials.hashicorp.…`) | Environment | Default |
|---|---|---|---|
| `address` | `address` | `VAULT_ADDR` | none, required |
| `mount` | `mount` | `VAULT_MOUNT_PATH` | none, required. May contain slashes, such as `tenants/abc` |
| `kv_version` | `kv-version` | | `2`. Also `1`, or `auto` |
| `path_template` | `path-template` | | `{{ip}}` |
| `default_path` | `default-path` | | the template with `default` in place of each placeholder |
| `namespace` | `namespace` | `VAULT_NAMESPACE` | none (Vault Enterprise only) |
| `fields.username` | `field.username` | | `username` |
| `fields.password` | `field.password` | | `password` |
| `fields.priv_password` | `field.priv-password` | | `priv_password` |
| `fields.community` | `field.community` | | `community` |
| not accepted | `ca-cert` | `VAULT_CACERT` | none |
| not accepted | `insecure-skip-verify` / `no-insecure-skip-verify` | `VAULT_SKIP_VERIFY` | false |
| not accepted | not accepted | `VAULT_TOKEN` | none, required |

`credentials.timeout` (flag `--credentials.timeout`, default `5s`) bounds each Vault read, including its retries.

mibpool always talks to the configured address. `VAULT_AGENT_ADDR`, which the Vault command line and SDK use to
redirect requests to a local Vault Agent, is ignored.

The token, the CA certificate and the skip-verify switch cannot be set in `targets.yaml`. A `targets.yaml` is
usually kept in git or in a shared folder, and it must never carry a token or switch off certificate checks.

`kv_version`:

- `2` (default) reads a KV version 2 mount.
- `1` reads a KV version 1 mount.
- `auto` asks Vault which version the mount is, once, and remembers it. This is what the `vault kv` command
  does. It needs a token that can reach the mount.

Startup checks the configured version against the mount and refuses to start if they differ.

### `path_template`

The path of a device's secret inside the mount. It may use:

| Placeholder | Replaced by |
|---|---|
| `{{ip}}` | the device IP from the request, normalised |
| `{{hostname}}` | the `hostname` query parameter of the request |
| `{{serialnumber}}` | the `serialnumber` query parameter of the request |

Examples:

| Template | Secret read for device 10.1.2.3 |
|---|---|
| `{{ip}}` | `10.1.2.3` |
| `pdu-{{ip}}` | `pdu-10.1.2.3` |
| `tenant@example.com/{{ip}}` | `tenant@example.com/10.1.2.3` |
| `{{hostname}}-{{serialnumber}}` | for example `node-a-SN1` |

The fixed text may contain `/` to reach a subfolder. Rules, checked when mibpool starts:

- no empty segments (no leading, trailing or doubled slash), and no `.` or `..` segment
- no spaces, control characters, or any of `\ ? # { }`
- only the three placeholders above

Values substituted into a placeholder are held to a stricter rule, because `hostname` and `serialnumber` come
from the HTTP request: a value may not contain `/`, `..`, a space, a control character, or any of `\ ? # { }`.
A request such as `hostname=../other-tenant/x` is answered with 400 and never reaches Vault. If the template uses
`{{hostname}}` or `{{serialnumber}}`, the request must send it.

### The `default` secret

When a device has no secret of its own (or its secret lacks a needed key), mibpool tries a shared secret.
By default it is the template with `default` in place of every placeholder:

| Template | Default secret |
|---|---|
| `{{ip}}` | `default` |
| `tenant@example.com/{{ip}}` | `tenant@example.com/default` |
| `pdu-{{ip}}` | `pdu-default` |

Set `default_path` to use another secret, for example `shared/pdus`. It is a fixed path with no placeholders.

### IPv6

mibpool normalises the target before building the path: the scheme, brackets and port are removed, and an IPv6
address is written in its compressed, lower-case form. Name the secret that way. `2001:0DB8:0:0:0:0:0:1` is read as
`2001:db8::1`. DNS names are refused: the target must be an IP address.

## Set up Vault

### Mount

```bash
vault secrets enable -path=snmp -version=2 kv          # KV version 2 (recommended)
vault secrets enable -path=snmp1 -version=1 kv         # or KV version 1
vault secrets enable -path=tenants/abc -version=2 kv   # a mount name can contain slashes
```

### Secrets

One secret per device, named by the path template (by default the IP):

```bash
# v1 / v2c device
vault kv put snmp/10.1.2.3 community=my-community

# v3 authPriv device
vault kv put snmp/10.1.2.4 username=monitor password=auth-pass priv_password=priv-pass

# shared secret for devices that have none of their own
vault kv put snmp/default community=shared-community

# a tenant folder
vault kv put snmp/tenant@example.com/10.1.2.4 username=abc password=abc-auth priv_password=abc-priv
```

Values should be text. A whole number such as `1234` is accepted and used as the text `1234`. Anything else is
refused with a clear log line: Vault rewrites decimals (`1.10` is stored as `1.1`) and large integers lose digits
before mibpool can see them, so store such values as text. Booleans, lists, objects and `null` are never accepted.
An empty value counts as missing.

A deleted secret (KV v2 soft delete) counts as not found.

### Policy

A token needs read access to the secrets, and nothing else. **KV version 2 policies must include `data/` after
the mount name**, because that is the real API path.

At startup mibpool also calls `auth/token/lookup-self` to log the token's expiry. Every token has that permission
through Vault's `default` policy. A token created with `-no-default-policy` does not: mibpool still starts and
reads secrets, but logs `token cannot look itself up` and cannot warn about expiry. To get the expiry check, add

```hcl
path "auth/token/lookup-self" { capabilities = ["read"] }
```

to that token's policy. A token Vault calls *invalid* or *expired* is different: mibpool refuses to start.

```hcl
# KV version 2: one tenant folder only
path "snmp/data/tenant@example.com/*" {
  capabilities = ["read"]
}
```

```hcl
# KV version 2: the whole mount
path "snmp/data/*" {
  capabilities = ["read"]
}
```

```hcl
# KV version 1: no data/
path "snmp1/tenant@example.com/*" {
  capabilities = ["read"]
}
```

The most common mistake is writing `snmp/tenant@example.com/*` for a KV version 2 mount. It does not match
`snmp/data/tenant@example.com/…`, and every lookup gets 403. (A broad glob such as `snmp/*` also covers `snmp/data/…`
and works.)

mibpool only reads single secrets. It does not need `list`.

```bash
vault policy write mibpool-abc - <<'EOF'
path "snmp/data/tenant@example.com/*" { capabilities = ["read"] }
EOF
```

### Token

Vault tokens normally expire after 32 days (the default). mibpool does not renew its token, so use a **periodic
token**, which Vault renews for as long as something renews it, or a token with a TTL long enough for your
rotation plan, and put a calendar reminder on it:

```bash
vault token create -policy=mibpool-abc -period=768h -display-name=mibpool-abc
```

Give the resulting token to mibpool as `VAULT_TOKEN`. To rotate it, create a new token and restart mibpool with
the new value.

Do not use a root token. mibpool logs a warning at startup if it finds one. A per-tenant token with a
per-tenant policy is what keeps one tenant from reading another's secrets.

To check a token, with the token in `VAULT_TOKEN`:

```bash
vault token lookup        # shows policies, ttl and expire_time
```

mibpool logs the same information at startup (`HashiCorp Vault token checked`) and warns if less than seven days remain.

## Tenants and subfolders

Run **one mibpool per tenant**. Each instance gets its own token, its own policy and its own path template:

```yaml
credentials:
  provider: hashicorp
  hashicorp:
    mount: snmp
    path_template: "tenant@example.com/{{ip}}"
```

The token's policy is the real wall between tenants. The path template and mibpool's own checks are a second layer.
The tenant name is fixed in the configuration. mibpool does not take it from the request.

A subfolder name is just text. An email address such as `tenant@example.com` works. Avoid spaces.

## Run mibpool

### Command line

```bash
export VAULT_ADDR=https://vault.example.com:8200
export VAULT_TOKEN=hvs.xxxxx
mibpool \
  --credentials.provider=hashicorp \
  --credentials.hashicorp.mount=snmp \
  --credentials.hashicorp.path-template='tenant@example.com/{{ip}}' \
  --targets.file=/etc/mibpool/targets.yaml ...
```

### Docker Compose

```yaml
services:
  mibpool:
    image: ghcr.io/asama-ai-labs/mibpool:latest
    command:
      - --targets.file=/etc/mibpool/targets.yaml
      - --credentials.provider=hashicorp
      - --credentials.hashicorp.mount=snmp
    environment:
      VAULT_ADDR: https://vault.example.com:8200
      VAULT_TOKEN: ${VAULT_TOKEN}      # from the shell or an .env file that is not committed
```

Keep the token in a `.env` file with mode `0600`, or in your secret store. Do not bake it into the image and do
not put it in `targets.yaml`.

## What happens at each scrape

For `GET /snmp?target=10.1.2.3&module=telemetry`:

1. mibpool picks the device's profile (`auth=` parameter, else `targets.<ip>.auth`, else `default_auth`) and works
   out which keys that profile needs.
2. It reads the device's secret. If that is missing or lacks a needed key, it reads the `default` secret.
3. If Vault has neither, it uses the secrets written in `targets.yaml` for that profile, then those of `default_auth`.
   Profiles that define no secrets there cannot be used this way.
4. It polls the device with the result. The profile in `targets.yaml` is never modified.

### Failures

| What happened | Answer to the scraper | Log line (level ERROR) |
|---|---|---|
| no secret, or no usable key, anywhere | `400` | `HashiCorp Vault secret not found` or `… is missing a required key` (names the key) |
| a needed key holds a boolean, list, object, null or an inexact number | `400`, and the default secret is **not** used | `HashiCorp Vault secret has an unusable value` (names the key and the reason) |
| target is not an IP, or `hostname` / `serialnumber` missing or unsafe | `400` | `HashiCorp Vault credential request is invalid`, with the `field` and the `problem` (never the value) |
| Vault unreachable, sealed, overloaded or timed out | `503`, unless a copy is cached (below) | `HashiCorp Vault unavailable; credentials not refreshed` |
| Vault answers 403: bad or expired token, or the policy does not cover the path | `503` | `HashiCorp Vault denied the request`, with a `hint` |

Vault being down never makes mibpool fall back to the secrets in `targets.yaml`: a Vault outage must be visible,
and an old password must not quietly stand in for it.

### Cache

- A secret that was read is reused for 5 minutes. A rotated secret is picked up within that time.
- "No such secret" is remembered for 30 seconds, so devices without their own secret do not cost two Vault reads
  per scrape. A secret you create is found within 30 seconds.
- Several scrapes for the same device at the same moment share one Vault read.
- A failed read is retried up to three times inside `credentials.timeout`.
- If Vault is **unavailable** (unreachable, sealed, 5xx) and mibpool still holds the last good copy of that secret,
  it uses that copy for as long as Vault stays unavailable, and logs the warning
  `HashiCorp Vault unavailable; using the last good copy of a secret` (at most once a minute). Scrapes for devices
  whose secret was never read still answer `503`. A removed secret is never served from an old copy. A 403 is never
  hidden behind an old copy.
- Cached copies live in memory only. Restarting mibpool while Vault is down loses them.
- Only the keys mapped by `fields` are kept, in memory only. Nothing is written to disk.

### Startup

mibpool checks, in this order, and refuses to start if:

- `VAULT_TOKEN` is not set, `address` or `mount` is missing or invalid, a path or template is invalid, or the CA
  file cannot be read
- Vault says the token is invalid or expired
- the mount is not a KV secrets engine, or has a KV version mibpool does not know
- the configured `kv_version` does not match the mount, or is `auto` and the mount cannot be determined

If Vault cannot be reached at that moment (for example it is sealed after a restart), mibpool logs a warning and
starts anyway. Scrapes that need Vault answer `503` until it is back.

It logs warnings for: a token that expires in under seven days, a root token, an `http://` address (the token and
secrets are sent unencrypted), and skipped certificate checks.

## TLS

Use an `https://` address in production. A `http://` address works, but anyone who can see the network can read the
token and the secrets.

- **A private CA:** `VAULT_CACERT=/path/to/ca.pem` (or `--credentials.hashicorp.ca-cert`) trusts that certificate
  authority in addition to the normal ones.
- **`VAULT_SKIP_VERIFY=true`** (or `--credentials.hashicorp.insecure-skip-verify`) turns certificate checking off.
  The connection is still encrypted, but anyone on the network can impersonate Vault and steal the token. Use it
  only for tests. mibpool logs a warning at startup. It has no effect on an `http://` address.
  If `VAULT_SKIP_VERIFY=true` is set in the environment, `--no-credentials.hashicorp.insecure-skip-verify` turns
  checking back on for this mibpool.

## Troubleshooting

Start with the mibpool log. Every failure above has a line that names the mount and the path. None of them contains
the token or a secret value.

| Symptom | Likely cause and fix |
|---|---|
| `VAULT_TOKEN is required when credentials provider is hashicorp` | the token is not in mibpool's environment. In Compose, check the `environment:` entry and the `.env` file |
| `credentials.hashicorp.address must be an http or https URL` | set `VAULT_ADDR`, `address:` or `--credentials.hashicorp.address`. It needs the `https://` or `http://` part |
| `credentials.hashicorp.mount is required` | set `VAULT_MOUNT_PATH`, `mount:` or `--credentials.hashicorp.mount` |
| `credentials.hashicorp.ca_cert is not accepted in the targets file` | the CA and skip-verify settings are environment or flag only. See [TLS](#tls) |
| `HashiCorp Vault rejected VAULT_TOKEN: the token is invalid or expired` | the token is wrong, revoked or expired. Create a new one and restart mibpool |
| `credentials.hashicorp.kv_version is 2 but mount "snmp" is KV version 1` | set `kv_version: 1`, or use `auto` |
| `cannot determine the KV version of mount "x": the mount does not exist or the token has no access to it` | check the mount name, and that the token's policy covers the mount |
| `HashiCorp Vault token cannot look itself up` (WARN) | the token has no access to `auth/token/lookup-self` (created with `-no-default-policy`). mibpool works; only the expiry warning is lost. See [Policy](#policy) |
| `mount "x" cannot be used: the mount is not a KV secrets engine` | the mount name points at another kind of engine (PKI, database, ...). Use the KV mount, or fix the name |
| `HashiCorp Vault denied the request` with hint `the policy does not allow this path` | the policy does not match the real path. For KV v2 it must be `<mount>/data/<path>` |
| `HashiCorp Vault denied the request` with hint `the token is invalid or expired` | the token died while mibpool was running. Replace it and restart |
| `HashiCorp Vault unavailable` | Vault is down, sealed, or unreachable from mibpool. Check `vault status`. After a Vault restart it must be unsealed. mibpool recovers by itself once Vault answers; no restart is needed |
| `HashiCorp Vault unavailable; using the last good copy of a secret` (WARN) | the same outage, but scrapes still work from copies read earlier. Fix Vault: devices that were never cached already answer `503` |
| `HashiCorp Vault is not reachable at startup; scrapes will retry` (WARN) | Vault was down or sealed when mibpool started. mibpool runs anyway and recovers when Vault is back |
| `HashiCorp Vault secret not found` | no secret at that path. Check the mount, the path template, and for IPv6 the compressed spelling |
| `HashiCorp Vault secret is missing a required key` | the secret exists, but lacks a key this profile needs. See [What mibpool reads](#what-mibpool-reads) |
| `HashiCorp Vault secret has an unusable value` | the value is not text or a whole number. Store it as text |
| `hostname is not a valid path segment` (HTTP 400) | the request sent a `hostname` or `serialnumber` with `/`, `..`, a space or similar |
| scrapes return `400` with `request timeout` or `incoming packet is not authentic` | mibpool got a secret from Vault, but the device did not accept it: the secret is wrong for that device |

## Try it locally

You can run the whole flow on one machine with a throwaway Vault.

```bash
# 1. A dev Vault (in-memory, plain HTTP, token "root"). For testing only.
vault server -dev -dev-root-token-id=root &
export VAULT_ADDR=http://127.0.0.1:8200 VAULT_TOKEN=root

# 2. A mount and some secrets.
vault secrets enable -path=snmp -version=2 kv
vault kv put snmp/127.0.0.5 community=lab-community
vault kv put snmp/127.0.0.6 username=labuser password=lab-auth-pass priv_password=lab-priv-pass
vault kv put snmp/default community=default-community

# 3. A token with a narrow policy, as you would give a tenant.
vault policy write mibpool-lab - <<'EOF'
path "snmp/data/*" { capabilities = ["read"] }
EOF
export VAULT_TOKEN=$(vault token create -policy=mibpool-lab -period=768h -field=token)

# 4. A fake device: any net-snmp snmpd answering on 127.0.0.x with the same community and v3 user.

# 5. mibpool.
mibpool --credentials.provider=hashicorp --credentials.hashicorp.mount=snmp --targets.file=./targets.yaml
curl 'http://127.0.0.1:9116/snmp?target=127.0.0.5&module=telemetry&vendor=raritan_px'
```

The Go tests that talk to a real Vault are skipped unless these are set:

```bash
export MIBPOOL_TEST_VAULT_ADDR=http://127.0.0.1:8200
export MIBPOOL_TEST_VAULT_TOKEN=<token that can read the lab secrets>
export MIBPOOL_TEST_VAULT_TENANT_TOKEN=<token limited to snmp/data/tenant@example.com/*>   # optional
go test ./internal/credentials/hashicorp/ -run TestRealVault -v
```

`internal/credentials/hashicorp/integration_test.go` lists the mounts and secrets they expect.
