# Tasks — Erasure-Coded Replication Mode (k+m)

## Code
- [ ] Mode 4 constant, config keys, validation, and explicit mode selection.
- [ ] EC descriptor in object metadata; shard key derivation.
- [ ] Encoder: shard splitting, parity computation, CRUSH placement, write
  quorum over shards, partial-write cleanup.
- [ ] Reader: fetch k verified shards, reconstruct, verify plaintext hash,
  degraded/unrecoverable handling; range reads reconstruct then slice.
- [ ] Repair/scrub/GC integration for shard lifecycle and metrics.
- [ ] S3 multipart assembled object path.
- [ ] Dependency: `klauspost/reedsolomon`.

## Tests
- [ ] Round-trip across k/m profiles; any-m losses; below-k failure.
- [ ] Descriptor survives config changes; mixed-mode cluster reads.
- [ ] Placement domain spread and degraded placement.
- [ ] Partial write, rebuild, GC, and S3 multipart coverage.
- [ ] Config defaults and invalid values.

## Docs
- [ ] `docs/GUIDES/CONFIGURATION.md` documents k/m/shard size and the explicit
  selection rule.
- [ ] `docs/REFERENCE/REPLICATION_STRATEGIES.md` adds mode 4 and its trade-offs.
- [ ] `conf/momo.conf` sample.
- [ ] ADR synced (`make adr-sync`).
- [ ] Blog post per Rule 76.
