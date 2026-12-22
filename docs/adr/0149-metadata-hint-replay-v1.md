# 0149-metadata-hint-replay-v1

## Status
Accepted

## Confidence
High

## Context
Metadata hints are normally replayed the moment SWIM reports a peer alive, but
a missed ALIVE transition (restart, hook installed late) is covered by a fixed
five-minute sweep. Adaptive gap 2.1 notes that convergence can wait up to five
minutes regardless of hint TTL, and operators have no telemetry for pending
hints or replay lag.

The local metadata cache TTL (`[momofs] metadata_ttl`) is refused with ENOTSUP
(#1323) because no cache exists yet, so deriving the cadence from the cache TTL
is not currently possible. This change adds a bounded configuration key with
the historical five-minute default, keeps immediate ALIVE replay and hint TTL
and per-peer caps unchanged, serializes replays per peer, and exposes pending
hint/replay-lag telemetry.

## Decision
- Bounded configurable replay cadence: `[momofs]` SHALL accept `metadata_hint_replay_seconds` as an integer in `[5, 3600]` with default `300`. Absent or empty values SHALL resolve to `300`. Values outside the range or non-integer values SHALL fail configuration load with an error wrapping `syscall.EINVAL` that names the key. The existing `[momofs] metadata_ttl` `ENOTSUP` refusal SHALL remain unchanged.
- Sweep uses the configured cadence: `startHintReplaySweep` SHALL accept a resolved interval, defaulting to five minutes when non-positive (programmatic config), and SHALL call `ReplayAllHints()` on each tick until cancellation. A nil provider SHALL return an already-closed channel without starting a goroutine. Immediate replay on the ALIVE transition SHALL remain unchanged, as SHALL hint TTL (`1h`) and per-peer cap (`4096`).
- Per-peer replay serialization: The metadata RPC provider SHALL allow at most one active replay per peer. A concurrent `ReplayMetadataHints(peer)` call for the same peer SHALL return without starting a second replay; after the active replay completes the guard SHALL be released so a later attempt runs. Other peers SHALL not be blocked.
- Pending-hint statistics: `CASStore.MetadataHintStats` SHALL return the pending hint count and oldest hint UnixNano timestamp across the bounded hints bucket (both 0 when empty).
- Prometheus metadata-hint metrics: The metrics exporter SHALL emit `momo_metadata_hints_pending` (gauge) and `momo_metadata_hint_replay_lag_seconds` (gauge, age of the oldest pending hint, 0 when empty or unavailable) on every scrape, both 0 when the storage provider is absent.
- Detailed health metadata-hints block: `/health/detailed` SHALL include a `metadata_hints` object with `pending`, `oldest_unix_nano`, and `replay_lag_seconds` when the storage provider implements the stats method, and SHALL omit it otherwise.
- Protocol independence: The change SHALL NOT modify handshake framing or transport wire behavior; it applies to metadata replication/hint replay on the P2P control path and leaves S3/data transports unchanged.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/100-hints-that-wait-for-the-sweep.md

## References
- Issue: #1446
- PR: #1496
- Spec: `openspec/changes/metadata-hint-replay-v1/`
- Blog: docs/blog/posts/100-hints-that-wait-for-the-sweep.md

