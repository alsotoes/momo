---
github_issue_id: 1427
github_issue_url: https://github.com/alsotoes/momo/issues/1427
github_issue_title: "feat(storage): erasure-coded replication mode (k+m)"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium, design]
github_pr_id:
---
# Change: Erasure-Coded Replication (Phase 1 Codec)

**PR:** https://github.com/alsotoes/momo/pull/1535

**Related Issues:** https://github.com/alsotoes/momo/issues/1427

## Why

Mode 4 needs k+m shard math and reconstruction before mode-4 storage wiring.

## What Changes

- Phase 1 pure-Go GF(256) systematic erasure codec in `src/storage/erasure.go`:
  `EncodeErasure(data,k,m)` returns k data + m Vandermonde parity shards with
  padding; `ReconstructErasure(shards,k,m)` reconstructs k data from any k of
  k+m shards, refuses below-k (`EIO`), validates bounds (`EINVAL`, max 32
  shards), avoids adding klauspost dependency in phase 1.
- Tests encode/reconstruct with two losses, below-k refusal, bounds.
- Docs/OpenSpec/ADR no-blog; mode 4 storage lifecycle/placement/repair/GC/S3
  wiring is follow-up phase tracked in tasks.

## Non-Goals

- No mode-4 storage integration in this phase, no shard placement/GC/repair,
  no new dependency yet.
