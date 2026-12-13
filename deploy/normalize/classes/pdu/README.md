# PDU class

Design: [`docs/pdu/rack-pdu-design.md`](../../../../docs/pdu/rack-pdu-design.md).

Packs under `vendors/`:

| Pack | `sysObjectID` | Device in the captures |
|------|----------------|------------------------|
| `panduit_pdu` | `1.3.6.1.4.1.19536.16` | E42G05L |
| `panduit_g5` | `1.3.6.1.4.1.19536.10` | P36E09M (inlet, phase, breaker; no outlet telemetry) |
| `raritan_px` | `1.3.6.1.4.1.13742` | PX3-5730-V2 |
| `geist_v5` | `1.3.6.1.4.1.21239.42` | Vertiv Geist IMD3 (`i03`) |
| `apc_pdu` | `1.3.6.1.4.1.318.1.3.4` (requires `318.1.1.26` rPDU2) | MIB only; tables checked on LibreNMS AP8959EU3, APDU9959EU3, AP7900B, AP8853 recordings |
| `eaton_pdu` | `1.3.6.1.4.1.534.6.6.7` (requires the same subtree) | LibreNMS eatonpdu_2 (EMA114-10), eatonpdu_daisychain (3 × EMAB33) recordings |
| `vertiv_liebert_pdu` | `1.3.6.1.4.1.476.1.42` (requires `476.1.42.3.8` lgpPdu) | LibreNMS liebert_mph2rg (MPH2 on RPC2) recording |

APC, Eaton and Liebert share their enterprise OIDs with UPSes, so these three
packs only match when `requires_oid` answers. Their synthetic scrapes are in
[`internal/normalize/testdata/synthetic/pdu-*`](../../../../internal/normalize/testdata/synthetic/)
and the tests in `internal/normalize/pdu_new_vendors_test.go`.

`pdu_id` is the PDU's position in a chain, `1` for a standalone unit: the
rPDU2 module number (APC), `strappingIndex + 1` (Eaton, whose host unit is
strapping index 0), `lgpPduEntryIndex` (Liebert). Environment probes use the
`snmp_pdu_sensor_*` metrics (`sensor_info`, `sensor_temperature_celsius`,
`sensor_humidity_ratio`, `sensor_health_info`).

`snmp-replay` replays `snmp-replay/walks/` as a read-only SNMPv2c agent (community `public`):

| Port | Device |
|------|--------|
| `:1161` | Panduit E42 |
| `:1162` | Panduit P36 |
| `:1163` | Raritan PX3 |
| `:1164` | Vertiv Geist IMD3 |

Point the exporter at `127.0.0.1:1161` (and `:1162`, `:1163`, `:1164`) with auth `public_v2`. Fixtures are in [`fixtures/testdata/pdu/`](../../../../fixtures/testdata/pdu/).
