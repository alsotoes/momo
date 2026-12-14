# Tasks — S3 Request-Header and QUIC Accept Timeouts

## Code
- [ ] Add `[s3] read_header_timeout` (seconds, default 10, valid 1..60) parsing and validation.
- [ ] Add `[server] quic_accept_timeout` (seconds, default 30, valid 1..300) parsing and validation.
- [ ] Add `Configuration.S3ReadHeaderTimeout()` / `QUICAcceptTimeout()` helpers with default constants.
- [ ] Move S3 header timeout from package-global `s3ReadHeaderTimeout` to a per-communicator field; keep `NewS3Communicator` 10 s default.
- [ ] Replace all `s3ReadHeaderTimeout` deadline uses in `src/transport/s3_communicator.go` with the communicator field.
- [ ] Thread `[s3] read_header_timeout` through `ProtocolFactory` for `s3-tcp`/`s3-quic` listen/accept and dial.
- [ ] Thread `[server] quic_accept_timeout` into `QUICListener.Accept` for connection and stream acceptance; remove hardcoded wired usage of `quicAcceptTimeout`.

## Tests
- [ ] Config defaults, overrides, boundary values, and invalid/out-of-range rejection for both keys; helper tests.
- [ ] S3 slow-header test with a configured short timeout; direct constructor keeps 10 s default.
- [ ] Factory injection tests for `s3-tcp`, `s3-quic`, and native/S3 QUIC listener accept.
- [ ] QUIC listener test proves configured timeout bounds connection/stream acceptance.
- [ ] Full suite, `-race` on transport/common, vet, gofmt, lint, and vendor parity.

## Docs
- [ ] `docs/GUIDES/CONFIGURATION.md`: `[s3] read_header_timeout` and `[server] quic_accept_timeout` tables with defaults, bounds, and tradeoffs.
- [ ] `conf/momo.conf`: commented sample keys.
- [ ] `docs/REFERENCE/ADAPTIVE_GAPS.md`: update S3 item 2.3 and add/update QUIC accept inventory entry.
- [ ] ADR synced (`make adr-sync`).
- [ ] Blog post per Rule 76.
