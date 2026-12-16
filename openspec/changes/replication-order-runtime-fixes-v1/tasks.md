# Tasks — Replication-Order Runtime Correctness Fixes

## Code
- [x] Track active mode and implement `promotion_policy=promote_top|follow_active` in `refreshOrder`.
- [x] Merge gossip digests as per-peer deltas instead of cumulative snapshots.
- [x] Decay only idle modes; add disabled-by-default canary interval/mode hook.
- [x] Pass placement replica count in PrimarySplay feedback; dial only initial target.
- [x] Wire `OrderForSize(meta.Size)` into server-coordinated mode selection.

## Tests
- [x] Degradation switch test without RAM threshold; follow_active vs promote_top.
- [x] Gossip delta aggregation + reset test.
- [x] Idle-only decay and canary tests.
- [x] Offline placement peer feedback failure and single-target dial test.
- [x] Size-bucket routing test; config validation/defaults; race/full suite.

## Docs
- [x] Update CONFIGURATION.md, conf/momo.conf, ARCHITECTURE.md, POLYMORPHIC_SYSTEM.md, ADAPTIVE_GAPS.md.
- [x] ADR synced and blog post per Rule 76.
