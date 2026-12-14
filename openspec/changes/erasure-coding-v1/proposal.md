---
github_issue_id: 1427
github_issue_url: https://github.com/alsotoes/momo/issues/1427
github_issue_title: "feat(storage): erasure-coded replication mode (k+m)"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, design, automation]
github_pr_id:
---
# Change: Erasure-Coded Replication Mode (k+m)

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1427 (business brief)
- https://github.com/alsotoes/momo/issues/928 (production-readiness roadmap, Phase 7)

## Why

Replication stores full copies. For large, durable datasets that means 3x or
5x overhead. Erasure coding stores k data shards plus m parity shards and
survives any m losses, cutting overhead while keeping the cluster usable from
any node.

## What Changes

- New replication mode 4, selected explicitly (client/config/replication order).
  It is not auto-selected by the polymorphic controller in v1.
- `[storage] erasure_data_shards` (k, default 4), `erasure_parity_shards`
  (m, default 2), and `erasure_shard_size`.
- Whole-object encoding: split into k equal data shards, compute m parity
  shards, place shards via CRUSH across failure domains.
- An EC descriptor in object metadata records k, m, shard size, original size,
  and shard identity, so any node can reconstruct from k verified shards.
- Write, read/reconstruct, repair, GC, scrub, metrics, and S3 multipart compose
  with the shard lifecycle.

## Non-Goals

- Migrating existing replicated objects to EC.
- Range/shard-level fast paths in v1: a range read reconstructs the object then
  slices it.
- Per-bucket or per-tenant EC profiles.
- Adaptive k/m or automatic mode selection.
- Erasure coding for metadata.

## Dependency

`github.com/klauspost/reedsolomon` (Apache-2.0) for GF arithmetic; no hand-rolled
coding matrices.
