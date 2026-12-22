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

**PR:** https://github.com/alsotoes/momo/pull/1476

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1425 (business brief)
- https://github.com/alsotoes/momo/issues/1146 (original dynamic replication order)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)
- https://github.com/alsotoes/momo/issues/1473 (authoritative finalTs overwrite ordering)
- https://github.com/alsotoes/momo/issues/1474 (trusted PrimarySplay feedback, shadow mode, guardrails, telemetry)
- https://github.com/alsotoes/momo/issues/1475 (decentralized SWIM-gossip observation, exploration, contextual sizing)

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
- Correct scoring: bytes/second throughput, configurable neutral unmeasured
  latency prior (default 0.5), decaying EWMA p99 estimate, and dynamic
  recomputation of the best latency/throughput extrema across tracked modes.
- Add `[replication_order] observation_source = control_plane | data_path`
  (default `control_plane` when enabled) and observe completed controller-local
  data-path uploads for server-coordinated modes (`Chain`, `Splay`), with mode,
  success, latency, and bytes. `PrimarySplay` and `ReplicationNone` stay out of
  the comparable data-path latency signal; cross-node aggregation is deferred
  to #1475 and trusted PrimarySplay end-to-end feedback to #1474.
- Resolve external-client downgrade from the active dynamic order.
- Keep `[replication_order] enabled=false` byte-for-byte behavior-preserving.

## Non-Goals

- Persistence, tenant overrides, promotion/demotion margins, and multi-node
  integration harness (remain in `dynamic-replication-order-v2`).
- Changing the default score weights or enabling the feature by default.
- Cross-node per-node observation and SWIM-gossip aggregation (#1475),
  trusted PrimarySplay end-to-end feedback / shadow mode / extended telemetry
  (#1474), or authoritative `finalTs` overwrite ordering (#1473).
