# Tasks — Native Control Deadlines and Progress-Aware Copies

## Code
- [x] Add `[server] native_control_timeout` / `native_operation_timeout` defaults, parsing, and validation.
- [x] Add `Configuration.NativeControlTimeout()` / `NativeOperationTimeout()` with default constants.
- [x] Extend `IdleTimeoutConn` with explicit read/write operation deadlines and precedence rules.
- [x] Add timeout fields/helpers to `MomoTCPCommunicator` and `MomoQUICCommunicator`; direct constructors keep defaults.
- [x] Thread config through `ProtocolFactory` listen/accept and dial for both native transports.
- [x] Replace hardcoded 5 s/10 s control and operation values in `momo_tcp.go` and `momo_quic.go`.
- [x] Remove `copyTimeout` heuristic; use progress-aware idle deadline and clear prior operation deadline before copy.

## Tests
- [x] Config defaults, overrides, zero/negative/non-integer rejection; helper methods.
- [x] `IdleTimeoutConn` operation deadline precedence vs idle and absolute; progressing read/write survives.
- [x] Factory injects configured timeouts for TCP and QUIC.
- [x] Slow progressing copy succeeds; stalled copy fails on idle timeout.
- [x] Existing transport/server tests, `-race`, full suite, lint, vet, fmt, vendor parity.

## Docs
- [x] `docs/GUIDES/CONFIGURATION.md` `[server]` table + `idle_timeout` wording.
- [x] `conf/momo.conf` sample keys.
- [x] `docs/REFERENCE/ADAPTIVE_GAPS.md` move item 2.1 to implemented.
- [x] ADR synced (`make adr-sync`); blog post per Rule 76.
