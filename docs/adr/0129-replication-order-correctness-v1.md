# 0129-replication-order-correctness-v1

## Status
Accepted

## Confidence
High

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
- Scoring Uses Real Units: Throughput SHALL be bytes per second, unmeasured latency SHALL use a configurable neutral prior (`[replication_order] unmeasured_latency_prior`, default `0.5`, validated in `[0, 1]`) rather than a perfect score, p99 SHALL decay via EWMA using the configured `alpha` instead of only ratcheting upward, and the best latency and throughput extrema SHALL be recomputed dynamically across tracked modes when scores are evaluated.
- Steady-State Observation: Completed data-path uploads SHALL contribute observations with mode, success, latency, and byte count only under `[replication_order] observation_source = control_plane | data_path` (default `control_plane`; invalid values fail with `EINVAL`). Data-path observation is controller-local and records only `Chain`/`Splay` uploads on the controller node, excluding `PrimarySplay` and `ReplicationNone`, with no double-counting.
- Dynamic Downgrade Order: External-client mode downgrade SHALL consult the active dynamic order, falling back to the static config order when the feature is disabled or unavailable. Cross-node order propagation remains deferred with #1475.
- Compatibility: The change SHALL NOT enable the feature, alter default weights, or change observable behavior when `enabled=false`.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/091-measuring-replication-order-in-the-right-units.md

## References
- Issue: #1425
- PR: #1476
- Spec: `openspec/changes/replication-order-correctness-v1/`
- Blog: docs/blog/posts/091-measuring-replication-order-in-the-right-units.md

