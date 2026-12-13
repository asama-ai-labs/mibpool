# Fixtures

The SNMP captures used by the normalizer tests and the golden files live in the [mibpool-fixtures](https://github.com/asama-ai-labs/mibpool-fixtures) repository, which is the `fixtures/` submodule here. It also holds the PDU walks (`pdu/<model>/snmp.walk`, snmpwalk output that `snmp-replay` can replay). Both repositories hold captures of lab devices only. Clone with `--recurse-submodules`, or run `git submodule update --init fixtures snmp-replay` in an existing clone. The layout is described in the fixtures repository's README.

Vendors we do not have hardware for are also checked against public recordings: see [test/snmprec](../test/snmprec/README.md). Those recordings are fetched at test time and are not fixtures.

## How a capture is sanitized

`tools/sanitize-fixtures` reads every `*.prom` under `fixtures`, every walk (`*.walk`), and every snmpsim recording (`*.snmprec`) under `fixtures`, in two passes. The code is in `internal/fixturesan`.

1. **Label rules.** A label whose name marks an identifier is replaced whole: serial numbers (`*Serial*`), service tags and Dell node IDs, Dell PPIDs and express service codes, asset tags, licence keys, UUIDs and GUIDs, MAC and SAS addresses, host names (`sysName`, `*HostName`, `*FQDN`, LLDP neighbour names), locations and contacts, switch port aliases and LLDP neighbour port descriptions and chassis IDs. A Dell PPID is also recognized by its shape under any label.
2. **Pattern rules.** MAC addresses, UUIDs, IPv4 addresses, e-mail addresses and DNS names are found anywhere inside a value, also inside a `0x`-hex display string. An IPv4 address must not be part of a longer dotted number (an OID or a firmware version), and in a walk or recording it counts only when its type is `IpAddress` or it is written in a URL.
3. **Identifier pass.** Every value found by 1 and 2 is then replaced wherever it appears in any other value of any file, ignoring case and, for MACs and UUIDs, separators: an iLO name that embeds the server serial, a logical-drive name that embeds the controller serial, a NIC product name that ends in its MAC. Free text such as a port alias is replaced only where it is the whole value.
In an snmprec recording, a hex value (`4x`, `64x`) is decoded first: printable bytes are checked as text, other bytes as a hex string, and the result is written back as hex. Numeric types are never changed. A line the sanitizer cannot read, such as one using an snmpsim variation module (`4:numeric`), fails the release check (`S-PARSE`): remove it or write the value out.
4. **Time.** Dell CIM event times (`20230101120000.000000-360`) are moved to the same instant in UTC.

Each placeholder keeps the shape of the value it replaces (MAC separators and case, `0x` prefixes, UUID dashes, whitespace), so the normalizer still parses it. The same real value always gets the same placeholder, in raw and canonical files, in walks, and under any label, so series that join on a serial or a MAC still join. The placeholders are listed in the fixtures README.

The real values are saved in `identifiers.json` in the state directory: `$MIBPOOL_SANITIZE_STATE`, else `mibpool-sanitize` in the user cache directory. A later run reuses them, and the release check uses them to find a value that comes back. The tool refuses a state directory inside a git work tree.

The rules cannot recognize free text a person typed into a field they do not know about: a description, an event message, a volume name. That is why every new capture also gets an LLM review and a human review (steps 5 and 6 below).

### Commands

Run these from the repository root:

```bash
export MIBPOOL_SANITIZE_STATE=<directory outside every repository>

go run ./tools/sanitize-fixtures               # rewrite fixtures in place
go run ./tools/gen-testdata -all               # regenerate every canonical *.prom from its *.raw.prom
go run ./tools/check-fixture-leaks             # release check; must print 0 finding(s)
go test ./internal/normalize/ ./internal/fixturesan/
```

`go run ./tools/sanitize-fixtures -text <file>...` replaces saved identifiers in docs that quote a capture, with the same placeholders.

When you add a rule, re-run `sanitize-fixtures` over the whole tree in the same change, then `gen-testdata -all`. Otherwise the release check fails for every file the new rule would change.

### Release check

`tools/check-fixture-leaks` must exit 0 before a release and before fixtures are pushed. `go test ./internal/fixturesan/` runs the same checks, without a state, on the checked-out fixtures, so CI fails too.

| Check | Fails when |
|-------|-----------|
| `S-RESAN` | the current sanitizer would still change a file: it was never sanitized, or was sanitized before a rule existed |
| `S-KNOWN` | a value saved in the state is present (with `-state`, or `$MIBPOOL_SANITIZE_STATE` set) |
| `S-HEX` | a `0x`-hex value decodes to a serial-like token |
| `S-TZ` | a Dell event time is not UTC |
| `S-PARSE` | a sample line cannot be parsed, so it could not be sanitized |
| `S-DENY` | a term from `-deny FILE` is present: site, customer and lab names, kept outside this repository |

`-text DIR` applies `S-KNOWN` and `S-DENY` to every text file under `DIR`, so docs and code can be checked too. A finding prints the check, file, line and label name, and never more than the first three characters of a value.

## Contributing a fixture

Treat a new capture as confidential until it has passed every step below. Do the work on your own machine, and do not push a branch, open a draft pull request or share the files until step 7.

### 1. Prepare the device

Capture a lab device if you can. Before capturing, remove what you can at the source, because the safest value is one the device never returns:

- Set `sysName`, `sysLocation` and `sysContact`, and the BMC and OS host names, to something generic.
- Clear switch port descriptions (`ifAlias`), or capture a switch whose ports are not labeled with server names.
- Leave asset tags, rack, room and data-centre fields empty.
- Clear the system event log if you do not need it.

### 2. Set up the state directory

```bash
export MIBPOOL_SANITIZE_STATE=~/mibpool-sanitize-state   # outside every git work tree, on an encrypted disk
```

### 3. Capture

Run mibpool with a targets file that has the device's auth profile, and list the device in a capture file outside the repository, one line per device:

```text
server:dell:192.0.2.10:PowerEdge R760
switch:dell_os10:192.0.2.20:S4148T-ON
```

```bash
scripts/scrape-fixtures.sh ~/mibpool-capture-targets.txt
```

The script scrapes `normalize=false` into `fixtures/<class>/<vendor>-<model>/`, then runs the sanitizer, `gen-testdata -all` and the release check. For a PDU, save its walk as `fixtures/pdu/<vendor>-<model>/snmp.walk` (`snmpwalk -v2c -On <host> .1.3.6.1 > snmp.walk`) or as an snmpsim recording (`snmp.snmprec`), then run the sanitizer on it. To produce the raw scrapes from a recording without the device, serve it with `go run -C snmp-replay . -data ../fixtures/pdu/<model>/snmp.walk`, point a mibpool target at that port, and scrape `normalize=false` as for a live device. Then run the same three tools. Do not `git add` anything yet.

### 4. Run the automated check

```bash
go run ./tools/check-fixture-leaks
```

It must print `0 finding(s)` with `MIBPOOL_SANITIZE_STATE` still set. A finding means a rule missed something. Fix the rule in `internal/fixturesan`, add a test for it with made-up values, re-run the sanitizer over the whole tree, and check again. Do not hand-edit the value away: the next capture from the same vendor would leak it again.

### 5. LLM review

The rules only know the shapes they were written for. Next, have an LLM read the capture for anything that identifies a site, a person, a device or a secret. Use only a model your organization approves for confidential data. If you have none, skip this step and do step 6 more thoroughly.

```text
You are reviewing a sanitized SNMP capture, rendered as Prometheus text, before it is
published in a public open source repository. Treat every label value as possibly
confidential. A leak is any value that could identify the organization that owns the
device, its site, a person, an individual device, or that is a secret.

Scope: fixtures/<class>/<dir>/ — every *.prom file. Also check the *.walk and *.snmprec files in
those directories.

Placeholders are safe, so do not report them: values starting DUMMY-, MACs starting
02:00:00:00, 0x5000DDDD SAS addresses, UUIDs starting 00000000-0000-4000-8000-,
192.0.2.x / 198.51.100.x / 203.0.113.x addresses, *.example.invalid, and public vendor
names, part numbers and firmware versions.

Look for, at minimum:
1. Names a person typed: sysName, sysLocation, sysContact, port aliases and descriptions,
   volume and RAID names, rack, room and data-centre names.
2. Host, domain, site and organization names anywhere in text, including event messages
   and LLDP neighbour data.
3. Device identifiers in any label or encoding: serial numbers, service tags, PPIDs,
   licence keys, MAC, WWN, SAS, UUIDs, including inside 0x-hex strings.
4. Secrets: community strings, user names, keys, tokens.
5. Timestamps with a local time zone.

Rules for your report:
- Never print a full value. Show at most the first 3 and last 2 characters (ab…yz).
- For each finding give: file, metric, label, what kind of value it is, why it might
  identify someone, and High, Medium or Low confidence.
- List the label names a name-based or regex sanitizer would miss here.
- Do not edit any file.
```

### 6. Human review

Read these yourself even when the LLM found nothing: every label of the `*system_info` and `*chassis_info` series, string labels on switch interface and LLDP series, and the first event log entries.

### 7. Open the pull requests

Open one pull request in the fixtures repository with the capture, and one here with any sanitizer, normalizer or doc change. Sign off every commit (`git commit -s`). The fixtures pull request says where the capture comes from and that you may publish it, the release-check result with the state directory, whether the LLM review ran and with which model, and any value you kept on purpose.

Keep the state directory after the merge. Never attach it, or any part of it, to an issue or pull request.

### If a leak is found after merge

Report it privately as described in [SECURITY.md](../SECURITY.md). The maintainers fix the rule, re-sanitize the tree, and rewrite the fixtures history so the value is gone from every commit.
