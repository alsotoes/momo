# 0129-replication-order-correctness-v1

## Status
Proposed

## Confidence
Low

## Context
The dynamic replication order compiles and exports metrics, but a follow-up
audit found correctness and observation defects:

1. `ReplicationPrimarySplay` is omitted from the "replicated" set, so
   `ReplicationNone` can be ordered ahead of a durable mode.
2. Peer broadcast failures are discarded, so success/error signals stay dead
   (`SuccessRate=1`, `ErrorRate=0`) after a failed mode switch.
3. Throughput ignores latency, unmeasured latency scores as perfect, and p99 is
   a monotonic latch that never recovers from a spike.
4. The tracker only observes controller switches, never steady-state uploads,
   so samples never accumulate and data-path degradation is invisible.
5. External-client downgrade reads the static config order instead of the
   active dynamic order.

## Decision
- All Replicated Modes Constrain None: The ordering constraint SHALL treat every mode other than `ReplicationNone` as replicated, including `ReplicationPrimarySplay`.
- Broadcast Failures Are Observed: A mode switch SHALL record failure when peer mode propagation fails, and SHALL distinguish full success from partial success.
- Scoring Uses Real Units: Throughput SHALL be bytes per second, unmeasured latency SHALL use a neutral prior rather than a perfect score, and p99 SHALL decay instead of only ratcheting upward.
- Steady-State Observation: Completed data-path uploads SHALL contribute observations with mode, success, latency, and byte count, under an explicit source policy that prevents double-counting with controller switch observations.
- Dynamic Downgrade Order: External-client mode downgrade SHALL consult the active dynamic order, falling back to the static config order when the feature is disabled or unavailable.
- Compatibility: The change SHALL NOT enable the feature, alter default weights, or change observable behavior when `enabled=false`.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1425
- PR: 
- Spec: `openspec/changes/replication-order-correctness-v1/`
- Blog: 

