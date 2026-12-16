# Tasks — Decentralized SWIM-Gossip Stigmergy and Anti-Starvation

## Code
- [x] Extend gossip PeerLoad with bounded per-mode digest encoding/decoding.
- [x] Add `node_local_observation` to allow non-controller local recording.
- [x] Add `gossip_aggregation` and merge newest peer digests into controller tracker.
- [x] Add `score_decay_seconds`/`score_decay_factor` with Tracker.Decay.
- [x] Add `size_buckets` parsing and bucket-aware OrderForSize.
- [x] Add replication_order BoltDB persistence store and restore/write wiring.

## Tests
- [x] Digest encode/decode bounds and truncation; node-local observation; aggregation de-duplication.
- [x] Decay, size-bucket ordering, invalid bucket config, persistence roundtrip, config defaults/overrides.
- [x] `-race` on touched packages and full suite.

## Docs
- [x] Update CONFIGURATION.md, conf/momo.conf, ARCHITECTURE.md, POLYMORPHIC_SYSTEM.md, ADAPTIVE_GAPS.md.
- [x] ADR synced and blog post per Rule 76.
