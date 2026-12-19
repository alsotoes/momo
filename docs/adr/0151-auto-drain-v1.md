# 0151-auto-drain-v1

## Status
Proposed

## Confidence
Low

## Context
Manual `[daemon.N] drain` and placement migration exist, but a node detecting
sustained degradation does not drain itself gracefully. Apoptosis (adaptive
model #4) lets a failing node remove itself from new placements while continuing
to serve reads, migrate owned bytes, and exit safely instead of failing hard.

## Decision
- Opt-in bounded configuration: `[auto_drain]` SHALL default disabled with bounded interval, disk/memory/ goroutine/latency thresholds, sustain_samples, cooldown, and timeout; invalid bounds SHALL fail load with `EINVAL`.
- Hysteresis and fail-safe sampling: The controller SHALL trigger only after `sustain_samples` consecutive unhealthy samples; a healthy sample resets the streak. Invalid or contradictory telemetry (NaN/Inf/negative or sampler error) SHALL reset the streak and never trigger. Cooldown SHALL suppress retries after an aborted drain.
- Safe drain, migration, and abort: On trigger, the node SHALL mark itself draining (new writes rejected), mark its placement node drained, and migrate under `timeout_seconds` while keeping reads served. Migration failure or timeout SHALL abort fail-safe: clear draining and placement drained marks, increment aborts, and start cooldown. On success SHALL close the listener and stop accepting.
- Cluster visibility and telemetry: Self-drain state SHALL be published via bounded gossip `MsgDrain` and exposed in `/health/detailed` `auto_drain` plus `momo_auto_drain_*` metrics. Peers SHALL update their placement map from the advertisement.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: docs/blog/posts/108-self-drain-with-a-safe-abort.md

## References
- Issue: #1450
- PR: 
- Spec: `openspec/changes/auto-drain-v1/`
- Blog: docs/blog/posts/108-self-drain-with-a-safe-abort.md

