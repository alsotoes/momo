---
github_issue_id: 1475
github_issue_url: https://github.com/alsotoes/momo/issues/1475
github_issue_title: "feat(replication_order): decentralized SWIM-gossip stigmergy, anti-starvation exploration, and contextual sizing"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, go, severity:low, automation, triage]
github_pr_id:
---
# Change: Decentralized SWIM-Gossip Stigmergy and Anti-Starvation

**PR:** https://github.com/alsotoes/momo/pull/1479

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1475 (business brief)
- https://github.com/alsotoes/momo/issues/1474 (PrimarySplay feedback and guardrails)
- https://github.com/alsotoes/momo/issues/1425 (correctness and observation foundation)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)

## Why

Observation was controller-local: under CRUSH placement, uploads hit other
nodes that had no way to contribute evidence. Greedy EWMA ranking can also
starve an unselected mode forever after a stale failure, large and small
payloads were ranked together, and learned per-mode stats vanished on restart.

## What Changes

- Allow every node to record local mode observations (`node_local_observation`)
  and publish a bounded per-mode digest inside the SWIM gossip load summary
  (`gossip_aggregation`); the controller merges newer peer digests into its
  tracker without double-counting unchanged snapshots.
- Add configurable score decay toward the neutral prior (`score_decay_seconds`,
  `score_decay_factor`) so stale samples lose confidence and unselected modes
  can be tried again.
- Add configurable payload-size bucket thresholds (`size_buckets`) and
  bucket-aware ordering (`OrderForSize`) so small-chunk and large-object regimes
  can rank modes independently.
- Persist tracker stats in BoltDB (`replication_mode_perf` bucket) at a
  configurable `persist_interval_seconds` and restore on startup.
- All limits and policies are configurable with default-preserving values
  (`node_local_observation=false`, `gossip_aggregation=false`,
  `score_decay_seconds=0`, `persist_interval_seconds=0`, empty `size_buckets`).
