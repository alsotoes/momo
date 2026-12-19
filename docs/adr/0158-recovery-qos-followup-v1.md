# 0158-recovery-qos-followup-v1

## Status
Proposed

## Confidence
Low

## Context
#1439 left two follow-ups: paused/throttled QoS waits could block shutdown, and
rebalance still bypassed the shared RecoveryQoS budget. EC repair (#1427) remains
a class seam only until implemented.

## Decision
- Shutdown-cancelled background waits: Store close SHALL cancel scrub/rebuild QoS waits and concurrency acquires via a close channel; cancellation SHALL stop background work cleanly without loading errors and SHALL NOT block `CASStore.Close`.
- Rebalance shares the RecoveryQoS budget: Rebalance shed/placement/domain passes SHALL wait and acquire through the `RecoveryRebalance` class when QoS is enabled; defaults (disabled/unlimited) SHALL preserve behavior; `[rebalance] max_bandwidth_mbps` remains.
- Disabled disk threshold allows resume: When `disk_pause_percent=0`, disk state SHALL NOT block resume; pause/resume hysteresis still uses latency thresholds.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1513
- PR: 
- Spec: `openspec/changes/recovery-qos-followup-v1/`
- Blog: 

