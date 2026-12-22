---
github_issue_id: 1459
github_issue_url: https://github.com/alsotoes/momo/issues/1459
github_issue_title: "feat(p2p): evaluate and add phi-accrual failure detection"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low, design]
github_pr_id:
---
# Change: Bounded Phi-Accrual Failure Detection

**PR:** https://github.com/alsotoes/momo/pull/1501

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1459 (tracking)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)

## Why

SWIM suspicion currently relies on elapsed time against an RTT-adjusted timeout
(`max(SuspicionTimeout, min(RTT*10, 5*SuspicionTimeout))`). There is no
statistical confidence score, so heterogeneous/WAN latency can produce false
suspicion and operators cannot inspect failure confidence per peer. Adaptive
models call for phi-accrual failure detection with bounded parameters,
hysteresis, and default-safe rollout.

## What Changes

- `src/p2p/phi.go` (new): bounded phi-accrual tracker per peer
  (inter-arrival window, normal mean/variance, finite phi clamp), `PhiConfig`
  (window 16–512 default 100, min samples 2–64 default 8, threshold 1–20
  default 8), bounded peer map (256 entries), `Observe`/`Score`, per-peer
  hysteresis latch state, counters for crossings and suspicions, and a
  `PhiStatus` snapshot for telemetry. Below min samples phi is 0.
- `src/common/config.go`/`struct.go`: `[p2p] phi_accrual_mode` (`off` default,
  `warn`, `enforce`), `phi_window_size`, `phi_min_samples`, `phi_threshold`;
  invalid values fail load with `EINVAL` naming the key. Default `off`
  preserves current SWIM behavior and creates no tracker.
- `src/p2p/gossip.go`: liveness contacts (`handleHeartbeat`, `handlePing`,
  `handleAck`, ping success) feed `Observe` when mode is `warn`/`enforce`.
  `checkSuspicion` keeps the existing timeout path unchanged; `enforce` adds a
  phi-threshold trigger with threshold/2 recovery hysteresis latch; `warn`
  records crossings/scores without state changes. Recovery stays on the
  existing ALIVE contact path.
- `src/server/metrics_exporter.go`/`daemon_runtime.go`/`server.go`: install
  phi telemetry provider after bootstrap; `/health/detailed`
  `phi_failure_detector` block (mode, config, per-peer scores, counters) and
  gauges/counters `momo_phi_score{peer="<id>"}`,
  `momo_phi_threshold_crossings_total`, `momo_phi_suspicions_total`,
  `momo_phi_enabled` (zero/empty without provider).
- Tests: tracker math (min samples, finite clamp), deterministic synthetic
  latency/jitter/loss evaluation comparing timeout vs phi detection latency
  and false positives, hysteresis/no-oscillation, window/peer-map bounds,
  concurrent observe/score race, config defaults/modes/invalid, health/metrics
  populated/zero, existing SWIM tests unchanged.
- Docs: P2P.md, ARCHITECTURE.md §4b, CONFIGURATION `[p2p]`, conf/momo.conf,
  ADAPTIVE_GAPS; ADR via `make adr-sync`; blog post 103 with bidirectional
  related links and STANDARDS link.

## Non-Goals

- No replacement of SWIM gossip/incarnation and no wire/RPC changes.
- No immediate drain/data deletion on a single phi spike.
- No change to `RTTAlpha`, adaptive timeout multipliers, or default `off`
  behavior.

## Impact

Default behavior and wire compatibility are unchanged. Operators can opt into
`warn` for evaluation or `enforce` for an additional phi-based suspicion input
with bounded parameters and telemetry.
