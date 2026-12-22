# Tasks: Tunable Read Quorum

## Code

- [x] `[consistency] read_quorum` config defaults/validation
- [x] Metadata provider response counting + any/quorum/all enforcement (`EIO`)
- [x] Blob read quorum via local presence + verified survivor Fetch (`EIO`)
- [x] Startup wiring for metadata provider and CASStore; invalid setter `EINVAL`
- [x] PR/merge/master checks

## Tests

- [x] Tests: config, blob any/quorum/all, partial failure, stale survivor, single replica

## Docs

- [x] Docs: CONFIGURATION, ARCHITECTURE, P2P, DESIGN_DECISIONS, ERROR_CODES, conf
- [x] ADR via `make adr-sync`, blog post + bidirectional related links, validators
