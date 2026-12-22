---
github_issue_id: 1480
github_issue_url: https://github.com/alsotoes/momo/issues/1480
github_issue_title: "bug(replication_order): fix runtime switch, gossip double-counting, decay, feedback, and size-bucket wiring (#1474/#1475 follow-up)"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [bug, go, severity:high, correctness, triage]
github_pr_id:
---
# Change: Replication-Order Runtime Correctness Fixes

**PR:** https://github.com/alsotoes/momo/pull/1481

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1480 (business brief)
- https://github.com/alsotoes/momo/issues/1474 (PrimarySplay feedback and guardrails)
- https://github.com/alsotoes/momo/issues/1475 (SWIM stigmergy, decay, size buckets)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)

## Why

Post-merge audit found five runtime defects: order changes never updated the
active mode, cumulative gossip merges inflated samples, decay touched active
modes and lacked re-exploration, PrimarySplay feedback reported success with
offline placement peers and dialed all daemons, and size buckets were not used
on the live write path.

## What Changes

- `refreshOrder()` tracks the active mode and, under `promotion_policy =
  promote_top` (default), switches to the newly promoted top mode when the
  durability floor allows; `follow_active` only realigns the index.
- Gossip aggregation merges only per-peer sample deltas since the last snapshot
  (reset-safe), preventing quadratic sample inflation.
- `DecayIdle` decays only modes idle for at least the decay interval; added
  optional `canary_interval_seconds`/`canary_mode` exploration hook (off by
  default).
- PrimarySplay feedback uses placement size as `replicas`, so an offline peer
  reports failure, and sends feedback only to the initial target daemon rather
  than dialing every daemon.
- `OrderForSize(meta.Size)` is wired into server-coordinated per-upload mode
  selection when `size_buckets` is configured.

All new keys are validated, configurable, and default-preserving.
