---
github_issue_id: 1447
github_issue_url: https://github.com/alsotoes/momo/issues/1447
github_issue_title: "feat(observability): expose replication clock-skew observations and refusal counts"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low, triage]
github_pr_id:
---
# Change: Replication Clock-Skew Telemetry

**PR:** https://github.com/alsotoes/momo/pull/1494

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1447 (tracking)
- https://github.com/alsotoes/momo/issues/1451 (load telemetry follow-up)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)

## Why

The replication-mode update guard rejects timestamps more than ten minutes in
the future to stop a skewed or hostile clock from freezing the cluster's mode.
That guard is a correctness barrier and must not be weakened. Operators have no
telemetry, though, to tell whether refusals are due to bad NTP, which source
was rejected, or how far ahead the observed clock skew was.

Adaptive gap 2.2 recommends keeping the guard fixed and exposing observed skew
and refusal counts so operators fix time sources rather than weakening the
guard. This change implements that observability layer without changing apply
semantics.

## What Changes

- `src/server/replication_state.go`: record max observed future skew, skew
  refusal count, last refusal timestamp and sanitized source on the apply path;
  add `applyFrom` so the control handler passes the remote source. Existing
  `apply`/`applyAt` signatures and guard behavior stay unchanged.
- `src/server/replication.go`: pass the authenticated remote address as the
  refusal source to `applyFrom`.
- `src/server/metrics_exporter.go`: install a replication-state telemetry
  provider on `daemonRuntime` and emit Prometheus series
  (`momo_replication_clock_skew_seconds`,
  `momo_replication_clock_skew_refusals_total`,
  `momo_replication_clock_skew_last_refusal_timestamp_seconds`) plus a
  `replication_clock_skew` block in `/health/detailed`. No source label in
  Prometheus (bounded cardinality); source stays in the per-node health JSON.
- Tests: refusal counting, max skew observation, scrape output/reset, health
  JSON shape/sanitization, existing guard tests unchanged.
- Docs: `docs/REFERENCE/ADAPTIVE_GAPS.md` 2.2, `docs/ARCHITECTURE.md`,
  `docs/REFERENCE/P2P.md`, `docs/REFERENCE/ERROR_CODES.md`,
  `docs/GUIDES/CONFIGURATION.md` operator guidance, plus ADR/blog.

## Non-Goals

- No change to `maxReplicationClockSkew` or any ordering/guard semantics.
- No new config key.
- No wire/protocol change.

## Impact

Default behavior unchanged. Observability only; no new goroutines, no hot-path
allocation changes, bounded metric label cardinality.
