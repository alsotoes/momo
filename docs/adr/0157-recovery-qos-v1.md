# 0157-recovery-qos-v1

## Status
Proposed

## Confidence
Low

## Context
Scrub had no rate limit, rebuild was bounded only by workers, and rebalance had
its own cap. One shared bounded scheduler keeps background recovery from
starving foreground traffic and gives future EC repair the same budget.

## Decision
- Bounded opt-in configuration: `[recovery_qos]` SHALL default disabled with zero rates/concurrency (unlimited) and hysteresis thresholds; invalid negative values or resume > pause SHALL fail load with `EINVAL`.
- Per-class rate and concurrency limits: Enabled QoS SHALL apply bounded token buckets per class (ops and bytes) and a bounded concurrency semaphore to scrub and rebuild waits; rates above burst are consumed in bounded chunks; waits honour context cancellation.
- Foreground-pressure hysteresis: Observing foreground latency or disk above pause thresholds SHALL pause background work; work SHALL resume only when latency is at/below the resume threshold and disk is below the disk pause threshold.
- Telemetry: The scheduler SHALL expose waits, bytes, throttled count, pause count, active slots, paused state and hints via `momo_recovery_qos_*` metrics and an optional `/health/detailed` `recovery_qos` block omitted when disabled.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: docs/blog/posts/110-one-background-budget.md

## References
- Issue: #1439
- PR: 
- Spec: `openspec/changes/recovery-qos-v1/`
- Blog: docs/blog/posts/110-one-background-budget.md

