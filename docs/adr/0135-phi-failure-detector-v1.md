# 0135-phi-failure-detector-v1

## Status
Accepted

## Confidence
High

## Context
SWIM suspicion currently relies on elapsed time against an RTT-adjusted timeout
(`max(SuspicionTimeout, min(RTT*10, 5*SuspicionTimeout))`). There is no
statistical confidence score, so heterogeneous/WAN latency can produce false
suspicion and operators cannot inspect failure confidence per peer. Adaptive
models call for phi-accrual failure detection with bounded parameters,
hysteresis, and default-safe rollout.

## Decision
- Phi configuration with bounded values: `[p2p]` SHALL accept `phi_accrual_mode` (`off` default, `warn`, `enforce`), `phi_window_size` (16–512, default 100), `phi_min_samples` (2–64, default 8), and `phi_threshold` (1–20, default 8). Invalid values SHALL fail configuration load with an error wrapping `syscall.EINVAL` naming the key. `phi_min_samples` SHALL NOT exceed `phi_window_size`. Absent keys SHALL resolve to defaults.
- Bounded phi tracker math: The tracker SHALL keep a fixed-size inter-arrival window per peer (max 256 tracked peers), compute normal mean/variance from observed contact intervals, and return phi = `-log10(Q(x))` where `x = (elapsed - mean) / stddev`, clamped to a finite maximum. Before `min_samples` intervals are observed it SHALL return 0. `Observe(peer, now)` SHALL be safe for concurrent readers/writers and SHALL not grow memory unboundedly.
- Phi mode integration: In `off` mode no phi tracker SHALL be created and SWIM behavior SHALL match the pre-change implementation. In `warn` mode contacts SHALL feed the tracker and crossings/scores SHALL be recorded without changing peer state. In `enforce` mode, `checkSuspicion` SHALL keep the existing timeout path and additionally mark an ALIVE peer SUSPECT when `phi > threshold`.
- Phi hysteresis latch: A per-peer latch SHALL prevent repeated phi-triggered suspicion until phi drops below `threshold/2`, preventing oscillation after recovery.
- Phi telemetry: When phi is enabled (`warn`/`enforce`) the daemon SHALL install a phi telemetry provider. `/health/detailed` SHALL include a `phi_failure_detector` object with mode, window, min samples, threshold, per-peer scores (bounded), crossings, and suspicions when a provider is installed, and omit it otherwise. `/metrics` SHALL emit `momo_phi_score{peer="<id>"}` per tracked peer, `momo_phi_threshold_crossings_total`, `momo_phi_suspicions_total`, and `momo_phi_enabled` (0/empty when no provider).
- Protocol compatibility and evaluation evidence: No gossip/SWIM RPC payload, message type, or membership rule SHALL change. `warn` mode SHALL be available to evaluate detection latency and false positives against the existing timeout detector before enabling `enforce`; mixed-version clusters SHALL remain compatible because decisions are local.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/103-phi-accrual-without-guessing.md

## References
- Issue: #1459
- PR: #1501
- Spec: `openspec/changes/phi-failure-detector-v1/`
- Blog: docs/blog/posts/103-phi-accrual-without-guessing.md

