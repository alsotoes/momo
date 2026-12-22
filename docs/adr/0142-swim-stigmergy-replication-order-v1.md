# 0142-swim-stigmergy-replication-order-v1

## Status
Accepted

## Confidence
High

## Context
Observation was controller-local: under CRUSH placement, uploads hit other
nodes that had no way to contribute evidence. Greedy EWMA ranking can also
starve an unselected mode forever after a stale failure, large and small
payloads were ranked together, and learned per-mode stats vanished on restart.

## Decision
- Per-Node Observation and Bounded Gossip Digests: With `node_local_observation=true`, every node SHALL record local data-path observations even when it is not the controller. Every node SHALL include a bounded per-mode digest (at most 8 entries) in its gossip load summary.
- Controller Gossip Aggregation: With `gossip_aggregation=true`, the controller SHALL merge each peer's newest digest into its tracker and SHALL NOT re-merge an unchanged snapshot.
- Configurable Score Decay: With `score_decay_seconds > 0`, the controller SHALL periodically decay mode sample confidence and rates toward the neutral prior by `score_decay_factor` (0,1].
- Contextual Size-Bucketed Ordering: `size_buckets` SHALL accept comma-separated ascending positive byte thresholds. Observations SHALL update the matching size bucket, and `OrderForSize(size)` SHALL rank using that bucket's stats while the global order remains available.
- Durable Tracker State: With `persist_interval_seconds > 0`, tracker stats SHALL persist to the `replication_mode_perf` BoltDB bucket under the node data directory and restore on restart.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/094-let-every-node-teach-the-order.md

## References
- Issue: #1475
- PR: #1479
- Spec: `openspec/changes/swim-stigmergy-replication-order-v1/`
- Blog: docs/blog/posts/094-let-every-node-teach-the-order.md

