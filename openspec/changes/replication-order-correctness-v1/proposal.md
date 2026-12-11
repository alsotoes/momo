---
github_issue_id: 1425
github_issue_url: https://github.com/alsotoes/momo/issues/1425
github_issue_title: "fix(replication_order): close observation, constraint, scoring, and S3 fallback gaps (#1146 follow-up)"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [bug, go, severity:high, unchecked-error, correctness]
github_pr_id:
---
# Change: Replication-Order Correctness and Observation

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1425 (business brief)
- https://github.com/alsotoes/momo/issues/1146 (original dynamic replication order)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)

This split isolates the correctness audit from the remaining feature phases in
`dynamic-replication-order-v2` (persistence, tenant overrides, margins). Both
changes touch the same package; this one must be able to close on its own.

## Why

The dynamic replication order compiles and exports metrics, but a follow-up
audit found correctness and observation defects:

1. `ReplicationPrimarySplay` is omitted from the "replicated" set, so
   `ReplicationNone` can be ordered ahead of a durable mode.
2. Peer broadcast failures are discarded, so success/error signals stay dead
   (`SuccessRate=1`, `ErrorRate=0`) after a failed mode switch.
3. Throughput ignores latency, unmeasured latency scores as perfect, and p99 is
   a monotonic latch that never recovers from a spike.
4. The tracker only observes controller switches, never steady-state uploads,
   so samples never accumulate and data-path degradation is invisible.
5. External-client downgrade reads the static config order instead of the
   active dynamic order.

## What Changes

- Correct constraint handling for all replicated modes.
- Propagate per-peer broadcast outcomes into mode observation.
- Correct scoring: bytes/second throughput, neutral unmeasured latency, and a
  non-monotonic p99 estimate.
- Observe completed data-path uploads with mode, success, latency, and bytes,
  with an explicit source policy so controller-only and data-path observation
  cannot double-count.
- Resolve external-client downgrade from the active dynamic order.
- Keep `[replication_order] enabled=false` byte-for-byte behavior-preserving.

## Non-Goals

- Persistence, tenant overrides, promotion/demotion margins, and multi-node
  integration harness (remain in `dynamic-replication-order-v2`).
- Changing the default score weights or enabling the feature by default.
