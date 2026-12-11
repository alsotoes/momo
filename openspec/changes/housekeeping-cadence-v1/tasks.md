# Tasks — Housekeeping Cadence

## Code
- [x] `auditPruneIntervalFor(retentionDays)` with [10m, 24h] clamp; loop uses it.
- [x] `multipartReapIntervalFor(ttl)` with [1m, 10m] clamp; reaper uses it.

## Tests
- [x] Audit: default cap, half-window, floor.
- [x] Multipart: default cap, half-TTL, floor.

## Docs
- [x] Configuration docs describe both derived cadences.
- [x] `docs/REFERENCE/ADAPTIVE_GAPS.md` inventory added and indexed.
- [x] ADR synced (`make adr-sync`).
- [x] Blog post per Rule 76.
