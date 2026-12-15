# Tasks — S3 Request-Header and QUIC Accept Timeouts

## Code
- [x] Add `[s3] read_header_timeout` (seconds, default 10, valid 1..60) parsing and validation.
- [x] Add `[server] quic_accept_timeout` (seconds, default 30, valid 1..300) parsing and validation.
- [x] Add `Configuration.S3ReadHeaderTimeout()` / `QUICAcceptTimeout()` helpers with default constants.
- [x] Move S3 header timeout from package-global `s3ReadHeaderTimeout` to a per-communicator field; keep `NewS3Communicator` 10 s default.
- [x] Replace all `s3ReadHeaderTimeout` deadline uses in `src/transport/s3_communicator.go` with the communicator field.
- [x] Thread `[s3] read_header_timeout` through `ProtocolFactory` for `s3-tcp`/`s3-quic` listen/accept and dial.
- [x] Thread `[server] quic_accept_timeout` into `QUICListener.Accept` for connection and stream acceptance; remove hardcoded wired usage of `quicAcceptTimeout`.

## Tests
- [x] Config defaults, overrides, boundary values, and invalid/out-of-range rejection for both keys; helper tests.
- [x] S3 slow-header test with a configured short timeout; direct constructor keeps 10 s default.
- [x] Factory injection tests for `s3-tcp`, `s3-quic`, and native/S3 QUIC listener accept.
- [x] QUIC listener test proves configured timeout bounds connection/stream acceptance.
- [x] Full suite, `-race` on transport/common, vet, gofmt, lint, and vendor parity.

## Docs
- [x] `docs/GUIDES/CONFIGURATION.md`: `[s3] read_header_timeout` and `[server] quic_accept_timeout` tables with defaults, bounds, and tradeoffs.
- [x] `conf/momo.conf`: commented sample keys.
- [x] `docs/REFERENCE/ADAPTIVE_GAPS.md`: update S3 item 2.3 and add/update QUIC accept inventory entry.
- [x] ADR synced (`make adr-sync`).
- [x] Blog post per Rule 76.
