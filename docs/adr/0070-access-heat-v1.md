# 0070-access-heat-v1

## Status
Accepted

## Confidence
High

## Context
R11 disk-pressure shedding uses oldest write time as the coldness proxy. That
mis-orders blobs that are old but frequently read versus new but unread. A
bounded, low-overhead read-access signal makes cold-data shedding prefer truly
cold blobs without weakening durability or adding locks to the hot path.

## Decision
- Opt-in bounded in-memory access-heat sketch: `CASStore` SHALL provide an opt-in fixed 4096-bucket atomic access-heat sketch keyed by blob hash, armed idempotently via `EnableAccessHeat`. When disabled, `RecordAccess`/`AccessHeat` SHALL be no-ops and memory SHALL NOT be allocated. When armed, `RecordAccess` SHALL be lock-free and allocation-free; bucket counts SHALL be approximate (collisions allowed) and ephemeral across restart.
- Bounded bucket usage and stats snapshot: Bucket usage SHALL never exceed 4096. `AccessHeatStats` SHALL report enabled, bucket capacity/used, total observations, and hot/fallback eviction counters.
- Read recording and cleanup: `CASStore.Get` SHALL record one access observation for the resolved hash after a successful blob open when heat is armed, without changing disabled behavior. `DropBlob`, GC orphan deletion, and scrub quarantine SHALL clear the hash's bucket and count an eviction as hot when heat was observed or fallback otherwise.
- Configurable and default-off ordering: `[rebalance] access_heat_enabled` SHALL be a boolean defaulting to `false`; invalid values SHALL fail configuration load with `EINVAL` naming the key. When enabled and armed, R11 shed selection and join-migration ordering SHALL prefer least-accessed blobs (ties: oldest ModTime) and decay the sketch once per rebalance evaluation. When disabled or heat is unknown, ordering SHALL fall back to historical oldest-write-first ordering.
- Bounded heat telemetry: `/health/detailed` SHALL include an `access_heat` object with enabled, bucket capacity/used, total observations, and hot/fallback eviction counts when the storage provider supports `AccessHeatStats`, and SHALL omit it otherwise. `/metrics` SHALL emit `momo_access_heat_enabled`, `momo_access_heat_buckets_used`, `momo_access_heat_observations_total`, `momo_access_heat_evictions_hot_total`, and `momo_access_heat_evictions_fallback_total`, zero/empty without a provider.
- Placement hint only: Access heat SHALL NOT influence durability, consistency, placement target selection, or wire protocols; it only orders cold-data shedding and join migration above the existing safety invariants.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/104-cold-data-from-access-heat.md

## References
- Issue: #1442
- PR: #1502
- Spec: `openspec/changes/access-heat-v1/`
- Blog: docs/blog/posts/104-cold-data-from-access-heat.md

