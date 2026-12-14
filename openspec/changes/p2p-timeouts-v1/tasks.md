# Tasks — Configurable P2P Transport Timeouts

## Code
- [x] `[p2p] write_timeout` / `read_timeout` with defaults 5 s / 30 s and
  positive validation when present.
- [x] `TCPTransportConfig` carries both; transport helpers fall back to defaults.
- [x] Wire `[p2p]` values in `startP2PTransport`.
- [x] QUIC dial uses `DialTimeout()`.

## Tests
- [x] Config defaults, overrides, and rejected values.
- [x] Transport default and override helpers.

## Docs
- [x] `docs/GUIDES/CONFIGURATION.md` documents both keys.
- [x] `conf/momo.conf` sample shows defaults.
- [x] ADR synced (`make adr-sync`).
- [x] Blog post per Rule 76.
