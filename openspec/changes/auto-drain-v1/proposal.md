---
github_issue_id: 1450
github_issue_url: https://github.com/alsotoes/momo/issues/1450
github_issue_title: "feat(server): add hysteresis-based automatic self-drain (apoptosis)"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium, design]
github_pr_id:
---
# Change: Hysteresis-Based Automatic Self-Drain (Apoptosis)

**PR:** https://github.com/alsotoes/momo/pull/1508

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1450 (tracking)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)
- https://github.com/alsotoes/momo/issues/1451 (load redirection sibling)

## Why

Manual `[daemon.N] drain` and placement migration exist, but a node detecting
sustained degradation does not drain itself gracefully. Apoptosis (adaptive
model #4) lets a failing node remove itself from new placements while continuing
to serve reads, migrate owned bytes, and exit safely instead of failing hard.

## What Changes

- Optional `[auto_drain]` config (default off): `enabled`, `interval_seconds`
  (5), `disk_percent` (95), `memory_percent` (90), `goroutine_count` (10000),
  `read_latency_ms` (0 disables), `sustain_samples` (3), `cooldown_seconds`
  (300), `timeout_seconds` (30); invalid bounds fail load with `EINVAL`.
- `common.Node.Drained` atomic flag; `ClusterMap.Placement` and rebalance target
  selection exclude drained nodes; `NewClusterMap` initializes it from config
  drain. Gossip `MsgDrain` (type 30, 1-byte state) publishes self-drain state so
  peers update their local placement map; `/health/detailed` `auto_drain` block
  and `momo_auto_drain_*` metrics expose state and counts.
- `src/server/auto_drain.go`: bounded sampler (disk usage, host memory pressure,
  goroutine count, average request latency), hysteresis (`sustain_samples`
  consecutive unhealthy samples), cooldown after aborted drain, invalid/contradictory
  telemetry resets (fail-safe), bounded migration timeout. On trigger: set
  draining (new writes rejected in `announceMetadataStatus`), mark node drained,
  run bounded placement migration passes, keep listener/reads serving during
  migration; on error/timeout abort, unmark drained, cooldown; on success close
  listener and return from accept loop.
- `daemonRuntime`: starts controller when enabled, wires gossip drain
  provider/observer and sampler, sets drained flag, migration runner.

## Non-Goals

- No forced durability downgrade or metadata loss; single-node/no-peers
  migration is a safe no-op. No autonomous restart supervisor; process exit
  follows listener close in the harness. No per-tenant drain policy.
