# Tasks — Configurable Outbound Dial and Idle Timeouts

## Code
- [x] `[server] dial_timeout` and `idle_timeout` with defaults 10 s / 30 s and
  positive validation.
- [x] `common.DialSocketWithContextAndTimeouts`; `Configuration.DialTimeout`
  and `IdleTimeout` resolvers.
- [x] Protocol factory and metrics replication broadcast use configured values;
  legacy `DialSocket` keeps defaults.

## Tests
- [x] Config defaults, overrides, and zero-value rejection.
- [x] Idle timeout fires on a silent peer through the new helper.

## Docs
- [x] `docs/GUIDES/CONFIGURATION.md` documents both keys.
- [x] ADR synced (`make adr-sync`).
- [x] Blog post per Rule 76.
