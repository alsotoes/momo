---
github_issue_id: 1439
github_issue_url: https://github.com/alsotoes/momo/issues/1439
github_issue_title: "feat(recovery): add unified background I/O QoS for scrub, rebuild, rebalance, and EC repair"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium, design]
github_pr_id:
---
# Change: Unified Background I/O QoS

**PR:** https://github.com/alsotoes/momo/pull/1510

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1439 (tracking)
- https://github.com/alsotoes/momo/issues/1427 (EC repair consumer)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)

## Why

Scrub had no rate limit, rebuild was bounded only by workers, and rebalance had
its own cap. One shared bounded scheduler keeps background recovery from
starving foreground traffic and gives future EC repair the same budget.

## What Changes

- Optional `[recovery_qos]` (default disabled, preserving historical behavior):
  `scrub_bytes_per_sec`, `scrub_ops_per_sec`, `rebuild_bytes_per_sec`,
  `rebuild_ops_per_sec`, `max_concurrency`, `pause_latency_ms`,
  `resume_latency_ms`, `disk_pause_percent`; invalid bounds fail load with
  `EINVAL`.
- `storage.RecoveryQoS`: per-class token buckets (ops and bytes), bounded
  concurrency semaphore, cancellation-aware waits, foreground-pressure pause
  with hysteresis (pause at high latency/disk, resume only at/below resume
  latency and below disk threshold), no new goroutines; stats snapshot.
- Scrub and rebuild call `Wait` + `Acquire` per blob; existing rebalance cap
  remains for rebalance; EC class is a seam for #1427.
- Foreground latency/disk observed from the existing load sampler; metrics
  `momo_recovery_qos_*` and optional `/health/detailed` `recovery_qos` block.
- Docs/tests/OpenSpec/ADR/blog.

## Non-Goals

- No new dependency, no default behavior change, no write-path/durability
  change; rebalance keeps existing `max_bandwidth_mbps` (mapped as separate class
  seam), EC repair consumer lands with #1427.
