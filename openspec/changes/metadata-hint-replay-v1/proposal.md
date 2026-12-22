---
github_issue_id: 1446
github_issue_url: https://github.com/alsotoes/momo/issues/1446
github_issue_title: "feat(metadata): make metadata-hint replay interval configurable or TTL-derived"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low]
github_pr_id:
---
# Change: Configurable Metadata-Hint Replay Cadence

**PR:** https://github.com/alsotoes/momo/pull/1496

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1446 (tracking)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)

## Why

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

## What Changes

- `src/common/config.go` / `struct.go`: add `[momofs]
  metadata_hint_replay_seconds` (`int`, default `300`, valid `5..3600`,
  `EINVAL` outside range). Absent/empty keeps `300`.
- `src/server/version_replication.go`: resolve the configured interval and
  pass it to `startHintReplaySweep`; keep the ALIVE-triggered replay immediate
  and unchanged.
- `src/p2p/metadata_rpc.go` / `metadata_hints.go`: per-peer in-flight replay
  guard so the ALIVE hook and sweep cannot interleave duplicate replays for the
  same peer. Replay count for other peers is unaffected.
- `src/storage/metadata_hints.go`: `MetadataHintStats()` returns pending count
  and oldest hint timestamp over the bounded hints bucket.
- `src/server/metrics_exporter.go`: optional `metadata_hints` block in
  `/health/detailed`; Prometheus `momo_metadata_hints_pending` and
  `momo_metadata_hint_replay_lag_seconds` (oldest hint age) emitted zero when
  no provider/data.
- Tests: config default/bounds/invalid/empty; interval resolution; sweep
  cadence and missed-transition replay; per-peer replay serialization/race;
  hint stats, scrape, and health surfaces.
- Docs: `docs/REFERENCE/ADAPTIVE_GAPS.md` (2.1 to implemented), `docs/ARCHITECTURE.md`
  §4j, `docs/REFERENCE/P2P.md`, `docs/GUIDES/CONFIGURATION.md` `[momofs]`,
  `conf/momo.conf`; ADR via `make adr-sync`; blog post 100 per Rule 76.

## Non-Goals

- No metadata cache/TTL implementation (`metadata_ttl` remains refused with
  ENOTSUP).
- No change to hint TTL (`1h`), per-peer cap (`4096`), or immediate ALIVE replay.
- No wire/protocol change.

## Impact

Default behavior unchanged: 5-minute sweep when the key is absent. Invalid
values fail load with `EINVAL`. Operators can shorten the sweep for faster
missed-transition convergence and monitor pending hints/lag. Bound floor
prevents busy loops.
