---
title: "Phi-Accrual Without Guessing: Bounded Failure Confidence for SWIM"
date: "2026-12-15T05:59:32Z"
draft: false
post_type: architecture
tags:
  - p2p
  - swim
  - failure-detection
  - observability
  - configuration
categories:
  - p2p
summary: "SWIM suspicion used a timeout adjusted by RTT EWMA, with no statistical confidence score. An optional phi-accrual detector adds a bounded inter-arrival score, warn/enforce modes, threshold/2 hysteresis, and telemetry while leaving default behavior and wire protocol unchanged."
artifacts: [{type: spec, path: openspec/changes/phi-failure-detector-v1}, {type: adr, path: docs/adr/0135-phi-failure-detector-v1.md}, {type: issue, id: "1459"}]
related: ["026-metrics-observability", "102-gossip-tunables-without-restart", "116-smaller-heartbeats-without-breaking-old-peers"]
difficulty: "intermediate"
pattern: "bounded-phi-accrual"
teaches:
  - "What phi-accrual scores and why it needs a bounded sample window"
  - "How warn mode enables default-safe evaluation before enforce"
  - "Why hysteresis (threshold/2 latch) prevents oscillation after recovery"
---

SWIM marks a peer SUSPECT when its last contact is older than an RTT-adjusted
timeout. That works well for stable clusters, but the decision is a single
boolean: elapsed exceeded a threshold. There is no confidence number, no way
to tell a borderline peer from a dead one, and no telemetry for how close a
healthy peer came to suspicion. Adaptive failure detection asks for a
statistical view — phi accrual — with bounded parameters and a safe rollout.

## The Real Problem

The gossiper already records liveness contacts: heartbeats, ping acks, and
heartbeat touches call `Peer.Touch()`, and ping success stores an EWMA RTT.
Suspicion runs every heartbeat interval and compares elapsed silence against
`max(SuspicionTimeout, min(RTT*10, 5*SuspicionTimeout))`.

Phi accrual changes the question from "is elapsed past a line?" to "given the
recent arrival distribution, how surprising is this silence?". It keeps a
window of inter-arrival intervals, estimates their mean and standard deviation,
and computes the tail probability that a gap at least this long is normal.
That probability converts to a phi score: a threshold like 8 means roughly a
1-in-10^8 surprise.

Making that useful in production needed four constraints:

1. **Bounded memory and work**: one window per peer, capped peers, no unbounded
   slices; scoring must not slow the gossip hot path.
2. **Default-safe rollout**: off by default; a `warn` mode to evaluate detection
   latency and false positives before enforcing.
3. **Hysteresis**: without a recovery gate, a single ping after a phi-triggered
   suspicion could immediately be re-suspected, causing flaps.
4. **Wire compatibility**: failure detection stays local; no RPC or membership
   rule changes, so mixed-version clusters remain compatible.

## Why the Obvious Solutions Failed

**Replace the timeout detector with phi.** Risky without evaluation on real
workloads and unnecessary: the timeout path already provides a floor. Keeping
it and adding phi as an opt-in additional input preserves every existing SWIM
test and behavior when `off`.

**Compute phi without a bounded window.** Unbounded history lets old latency
regimes dominate the distribution and costs unbounded memory. A fixed ring
window (16–512) bounds both.

**Use a single threshold for both entry and recovery.** If the suspicion
condition is `phi > threshold` and recovery is any contact, a peer that is
still silent can bounce ALIVE/SUSPECT on every tick. A latch that clears only
when `phi < threshold/2` gives hysteresis.

**Expose per-peer phi without bounds.** Peer IDs are cluster-sized in momo, so
a `peer` label is bounded, but the tracked map still needs a hard cap. The
tracker ignores new peers past 256 entries rather than growing without limit.

## The Solution

### 1. Bounded tracker with classic phi math

The phi tracker keeps a fixed-size ring of inter-arrival durations per peer.
On each `Observe(peer, now)` it records `now - last` (ignoring non-positive
deltas) into the window. `Score` computes mean and standard deviation of the
window, then:

```go
stddev := math.Sqrt(variance)
if stddev < float64(time.Millisecond) {
    stddev = float64(time.Millisecond)
}
x := (elapsed - mean) / stddev
q := 0.5 * math.Erfc(x/math.Sqrt2) // normal tail probability
phi := -math.Log10(q)
// Clamp to [0, MaxPhiScore=20]; below MinSamples return 0.
```

The 1 ms standard-deviation floor avoids division by zero for perfectly
periodic test streams; clamping keeps telemetry and logs finite.

### 2. Config bounds and modes

`[p2p]` gains four keys:

| Key | Default | Range |
|---|---|---|
| `phi_accrual_mode` | `off` | `off`, `warn`, `enforce` |
| `phi_window_size` | 100 | 16–512 |
| `phi_min_samples` | 8 | 2–64, must not exceed window |
| `phi_threshold` | 8 | 1–20 |

Invalid values fail configuration load with `EINVAL` naming the key. When mode
is `off`, `NewGossiper` creates no tracker at all, preserving the existing
suspicion path and adding zero scoring overhead.

### 3. Warn observes, enforce adds suspicion with a latch

Liveness contacts feed the tracker only when a tracker exists. Each
`checkSuspicion` pass evaluates every peer once:

- Existing timeout transitions still run unchanged.
- In `warn` mode, `Evaluate` updates scores and counts threshold crossings but
  never triggers a state change.
- In `enforce` mode, when phi is above threshold and the peer's latch is not
  set, the peer is marked SUSPECT and the suspicion counter increments. The
  latch clears only after phi falls below `threshold/2`, so an immediate
  recovery to ALIVE does not re-suspect while the gap is still statistically
  surprising.

Recovery stays on the existing ALIVE contact path. There is no drain, no data
deletion, and no single-spike destructive action.

### 4. Telemetry

When enabled, the daemon installs a phi provider on the metrics collector.
`/health/detailed` includes a `phi_failure_detector` block:

```json
"phi_failure_detector": {
  "mode": "enforce",
  "window_size": 100,
  "min_samples": 8,
  "threshold": 8,
  "scores": {"2": 1.25, "3": 9.5},
  "threshold_crossings": 2,
  "suspicions": 1
}
```

`/metrics` emits `momo_phi_enabled`, `momo_phi_score{peer="<id>"}`,
`momo_phi_threshold_crossings_total`, and `momo_phi_suspicions_total`. Without
a provider the gauges/counters render as zero and no score series are emitted;
`/health/detailed` omits the block.

## The Principle

> **Add Statistical Failure Detection Behind a Warn Gate**
> When an existing liveness detector works, add a statistical score as an
> opt-in additional input, not a replacement. Bound the sample window and
> tracked-peer map; validate configuration with named `EINVAL` errors; default
> to off; provide a warn mode that scores and counts without mutating state;
> and gate entry/recovery with asymmetric thresholds (latch until half the
> threshold) to prevent oscillation.
>
> **Applies when**: contacts arrive periodically, false suspicion is costly,
> and operators need to evaluate a detector before enforcing it.
> **Doesn't apply**: non-periodic or event-driven protocols without a stable
> inter-arrival distribution; or when the failure detector's decision must be
> globally consistent across nodes (phi is local).

## How We Verified

- Config tests cover off defaults, valid warn/enforce and bounds, and invalid
  mode/window/min-samples/threshold plus min > window (all `EINVAL` naming the
  key).
- Tracker tests cover insufficient samples returning 0, periodic healthy
  jitter staying below threshold, a delayed contact rising above threshold but
  remaining finite/capped, enforce hysteresis (first suspicion then latch
  suppression, cleared after recovery below threshold/2), and the 256-peer /
  window bounds.
- Deterministic synthetic evaluation compares detection latency against a 1 s
  timeout under healthy jitter (0 false positives) and stopped contacts (phi
  detects earlier than the timeout).
- Concurrent `Observe`/`Evaluate`/`Status` tests run under the race detector.
- Gossiper integration tests verify `warn` does not change state and records
  crossings, `enforce` marks suspect once and respects the latch, and `off`
  creates no tracker.
- Server tests cover populated/zero metrics and health include/omit.
- Existing SWIM tests run unchanged; `go test ./...`, `go test -race`,
  `goleak`, `go vet`, `gofmt`, and the linter pass.

## What Could Go Wrong (Failure Modes)

- **Small windows make noisy variance.** `phi_window_size` defaults to 100
  with a floor of 16; very small windows can make phi jumpy. Evaluation should
  use `warn` before `enforce`.
- **Perfectly periodic contacts** have zero variance; the 1 ms floor means a
  tiny delay can produce a high x and high phi. Real networks have jitter;
  simulated/loopback tests should expect that sensitivity.
- **Latched peer stays latched while silent.** The latch is per peer and only
  cleared by phi dropping below threshold/2; if a peer remains dead, the
  timeout path still marks OFFLINE as before.
- **Peer map churn beyond 256** is ignored by the tracker; the score for those
  peers stays 0 and only the existing timeout path applies.
- **Local decision only**: different nodes may compute different phi scores
  due to local observation times; that is consistent with SWIM's local failure
  detection and does not affect wire compatibility.

## When NOT to Use This

Do not enable `enforce` without evaluating `warn` telemetry first, and do not
use phi as a trigger for irreversible actions such as data deletion or
immediate drain. Do not apply phi to protocols whose contact intervals are
bursty rather than periodic without rethinking the distribution model; the
normal approximation is the classic choice, not a universal one.

## References / Dig deeper

- Specification: `openspec/changes/phi-failure-detector-v1/`
- Architecture decision: `docs/adr/0135-phi-failure-detector-v1.md`
- Sibling posts: [Metrics and Observability](/blog/posts/026-metrics-observability/), [Gossip Tunables Without a Restart](/blog/posts/102-gossip-tunables-without-restart/)
- Protocol and configuration: `docs/REFERENCE/P2P.md`, `docs/ARCHITECTURE.md` (§4b), `docs/GUIDES/CONFIGURATION.md` (`[p2p]`), `conf/momo.conf`
- Adaptive gaps: `docs/REFERENCE/ADAPTIVE_GAPS.md`
- Standards: [docs/CORE/STANDARDS.md](../CORE/STANDARDS.md)
- Code: `src/p2p/phi.go`, `src/p2p/gossip.go`, `src/server/metrics_exporter.go`, `src/common/config.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1459
