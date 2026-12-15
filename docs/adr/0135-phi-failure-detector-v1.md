# 0135-phi-failure-detector-v1

## Status
Proposed

## Confidence
Low

## Context
SWIM currently relies on RTT EWMA and adaptive timeouts. Heterogeneous or WAN latency can cause false suspicion and feed premature failover or drain decisions. Phi-accrual failure detection provides a statistical suspicion score over heartbeat arrival distributions.

## Decision
- Phi Score Computation: The failure detector SHALL compute a bounded phi suspicion score from recent heartbeat/ack inter-arrival samples using a documented window and minimum sample threshold.
- Hysteresis and Bounded State: Suspicion transitions SHALL use hysteresis and bounded per-peer sample state so healthy jitter cannot flap peers or exhaust memory.
- Compatible Rollout and Observability: The feature SHALL be bounded by explicit configuration/defaults, preserve existing SWIM wire behavior, and expose phi/threshold/decision telemetry.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1459
- PR: 
- Spec: `openspec/changes/phi-failure-detector-v1/`
- Blog: 

