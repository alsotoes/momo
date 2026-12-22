---
github_issue_id: 1438
github_issue_url: https://github.com/alsotoes/momo/issues/1438
github_issue_title: "feat(placement): add placement fingerprint, epoch guard, and placement-diff tool"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:high, design]
github_pr_id:
---
# Change: Placement Identity Fingerprint and Diff Tool

**PR:** https://github.com/alsotoes/momo/pull/1518

**Related Issues:** https://github.com/alsotoes/momo/issues/1438, https://github.com/alsotoes/momo/issues/1408, https://github.com/alsotoes/momo/issues/1427

## Why

Nodes computed targets from local config; differing weights, drain flags or
domains silently diverged. Operators need a fingerprint, mismatch guard, and
pre-rollout placement-diff tool.

## What Changes

- `common.PlacementFingerprint(ClusterMap)`: canonical SHA-256 over sorted
  node ID/address/weight/drain/normalized domain and algorithm version
  (`wrr-lite-v1`); same config -> same fingerprint; config changes alter it.
- Gossip `MsgPlacement` (type 31, bounded 128-byte fingerprint) advertises the
  local fingerprint; daemon compares peer fingerprints, logs/audits mismatch,
  sets mismatch metric/health, and refuses new writes while mismatched (reads
  remain available via stored replica sets/HasBlob).
- `/health/detailed` `placement` block and metrics
  `momo_placement_fingerprint_info` + `momo_placement_fingerprint_mismatch`.
- `common.DiffPlacements(a,b,samples,rf)` reports movement %, domain
  violations and capacity skew; CLI `-imp placement-diff -config A -config2 B`.
- Tests cover canonical/invariance, sensitive config changes, diff movement,
  wire bounds, metrics/health; docs/OpenSpec/ADR no-blog.

## Non-Goals

- No automatic union-read or epoch-driven config fetch; operator-triggered
  detection/guard and tooling only; no full-CRUSH change (#1454).
