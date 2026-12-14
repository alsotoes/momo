# Tasks — Configurable Homeostasis Watermarks and Throttle Factors

## Code
- [x] Config fields, defaults (80/90/50/25), parsing, and validation.
- [x] `HomeostasisThresholds` on the admission controller; `UpdateMetrics`
  uses the configured watermarks and limits with a defensive default fallback.
- [x] Inject `[server]` thresholds in `daemonRuntime`.

## Tests
- [x] Config defaults, overrides, and invalid combinations rejected.
- [x] Controller defaults, custom thresholds, recovery, and invalid fallback.

## Docs
- [x] `docs/GUIDES/CONFIGURATION.md` documents the four keys and ordering rules.
- [x] `conf/momo.conf` sample shows defaults and tuning guidance.
- [x] ADR synced (`make adr-sync`).
- [x] Blog post per Rule 76.
