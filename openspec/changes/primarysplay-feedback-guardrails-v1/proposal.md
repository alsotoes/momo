---
github_issue_id: 1474
github_issue_url: https://github.com/alsotoes/momo/issues/1474
github_issue_title: "feat(replication_order): trusted PrimarySplay end-to-end feedback, shadow/warn mode, and configurable guardrails"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, go, severity:medium, automation, triage]
github_pr_id:
---
# Change: Trusted PrimarySplay Feedback, Warn Mode, and Guardrails

**PR:** https://github.com/alsotoes/momo/pull/1478

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1474 (business brief)
- https://github.com/alsotoes/momo/issues/1425 (prerequisite correctness and observation)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)

## Why

`Chain`/`Splay` uploads wait for peer ACKs, so server-side latency reflects
cluster durability. `PrimarySplay` fans out from the client, so servers only
see one-hop local disk latency and cannot compare modes fairly. Enabling
self-tuning order also has no safe rollout mode, hysteresis, circuit breaker,
or high-IOPS sampling control.

## What Changes

- Add trusted native-client upload feedback (`ModeReplicationFeedback`) for
  `PrimarySplay`, carrying end-to-end latency, bytes, replicas, and acked
  replicas. Only authenticated native clients reach the sink; S3/external
  clients cannot inject scores. The controller records the feedback under the
  `data_path` observation policy.
- Add `[replication_order] mode = off | warn | auto` (`observe_only` aliases
  `warn`). `warn` computes rankings and exports gauges/logs proposals without
  mutating the live switch order. Legacy `enabled=true` maps to `auto`;
  `enabled=false` keeps `off`.
- Add configurable guardrails: `min_score_delta` hysteresis margin,
  `max_order_changes` per `order_change_window_seconds` circuit breaker.
- Add `sample_every_n` (default 1) to bound hot-path data-path observation
  frequency while allowing `1` for benchmarks.
- Export active mode, rank, switch/reorder counters, and per-mode component
  gauges in Prometheus.

## Non-Goals

- Cross-node SWIM-gossip aggregation (#1475).
- Changing default enablement or weights.
