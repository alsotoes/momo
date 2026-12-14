# Tasks — Size-Aware Replication Forwarding Deadline

## Code
- [x] Config fields, defaults (30 s / 10 MiB/s / 600 s), parsing, validation.
- [x] `replicationForwardDeadline` helper (base + size/rate, capped, legacy
  fallback when config is absent).
- [x] Per-job tracker deadline; `wait` falls back to the legacy global when unset.

## Tests
- [x] Deadline math: small, 100 MiB, 1 GiB, cap, scaling disabled, zero config.
- [x] Tracker uses the per-job deadline.
- [x] Config defaults, overrides, invalid values rejected.

## Docs
- [x] `docs/GUIDES/CONFIGURATION.md` documents the three keys and formula.
- [x] `conf/momo.conf` sample shows defaults.
- [x] ADR synced (`make adr-sync`).
- [x] Blog post per Rule 76.
