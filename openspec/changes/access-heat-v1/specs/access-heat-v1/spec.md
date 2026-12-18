# Bounded Access Heat for Cold-Data Shedding

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1442

Track bounded read-access heat and use it for R11 cold-data shedding and join
migration ordering while preserving default behavior, durability, and hot-path
overhead constraints.

## ADDED Requirements

### Requirement: Opt-in bounded in-memory access-heat sketch

`CASStore` SHALL provide an opt-in fixed 4096-bucket atomic access-heat sketch
keyed by blob hash, armed idempotently via `EnableAccessHeat`. When disabled,
`RecordAccess`/`AccessHeat` SHALL be no-ops and memory SHALL NOT be allocated.
When armed, `RecordAccess` SHALL be lock-free and allocation-free; bucket
counts SHALL be approximate (collisions allowed) and ephemeral across restart.

#### Scenario: Disabled sketch is a no-op

**Given** a CASStore that has not armed access heat
**When** `RecordAccess` is called
**Then** `AccessHeatEnabled` is false, `AccessHeat` returns 0, and stats report
capacity 4096 with zero usage

#### Scenario: Observations accumulate and decay

**Given** an armed sketch
**When** two reads of one hash and one of another are recorded
**Then** heat for the first hash is 2 and stats total observations is 3
**When** `DecayAccessHeat` runs
**Then** the first hash halves to 1

### Requirement: Bounded bucket usage and stats snapshot

Bucket usage SHALL never exceed 4096. `AccessHeatStats` SHALL report enabled,
bucket capacity/used, total observations, and hot/fallback eviction counters.

#### Scenario: Bounds hold with many hashes

**Given** an armed sketch
**When** observations are recorded for more than four times the bucket capacity
**Then** buckets used never exceeds 4096 and total observations equals the
number recorded

### Requirement: Read recording and cleanup

`CASStore.Get` SHALL record one access observation for the resolved hash after
a successful blob open when heat is armed, without changing disabled behavior.
`DropBlob`, GC orphan deletion, and scrub quarantine SHALL clear the hash's
bucket and count an eviction as hot when heat was observed or fallback
otherwise.

#### Scenario: Get records and DropBlob clears

**Given** an armed store and a stored object
**When** `Get` reads the object and then `DropBlob` drops it
**Then** heat was 1 after the read and is 0 after the drop
**And** stats count one hot eviction

#### Scenario: Disabled Get stays unchanged

**Given** a default store with heat disabled
**When** objects are written and read
**Then** heat stays disabled and no heat stats change

### Requirement: Configurable and default-off ordering

`[rebalance] access_heat_enabled` SHALL be a boolean defaulting to `false`;
invalid values SHALL fail configuration load with `EINVAL` naming the key. When
enabled and armed, R11 shed selection and join-migration ordering SHALL prefer
least-accessed blobs (ties: oldest ModTime) and decay the sketch once per
rebalance evaluation. When disabled or heat is unknown, ordering SHALL fall back
to historical oldest-write-first ordering.

#### Scenario: Invalid config is refused

**Given** `access_heat_enabled = maybe`
**When** configuration loads
**Then** loading fails with `syscall.EINVAL` naming `access_heat_enabled`

#### Scenario: Hot blob is retained while cold blobs shed

**Given** three blobs where the oldest-written blob has observed reads and the
other two have none, and `access_heat_enabled=true`
**When** a rebalance cycle sheds two blobs
**Then** the two cold blobs are pushed first
**And** the hot blob remains locally

#### Scenario: Disabled or unknown heat falls back to oldest write

**Given** heat disabled or all heat buckets unknown
**When** blobs are ordered for shedding
**Then** the oldest ModTime sorts first

### Requirement: Bounded heat telemetry

`/health/detailed` SHALL include an `access_heat` object with enabled, bucket
capacity/used, total observations, and hot/fallback eviction counts when the
storage provider supports `AccessHeatStats`, and SHALL omit it otherwise.
`/metrics` SHALL emit `momo_access_heat_enabled`,
`momo_access_heat_buckets_used`, `momo_access_heat_observations_total`,
`momo_access_heat_evictions_hot_total`, and
`momo_access_heat_evictions_fallback_total`, zero/empty without a provider.

#### Scenario: Health and metrics include heat stats

**Given** a storage provider implementing `AccessHeatStats`
**When** `/health/detailed` and `/metrics` are read
**Then** the health block and all five series reflect the stats

#### Scenario: Missing provider omits and zeroes

**Given** a storage provider without `AccessHeatStats`
**When** health is requested and metrics are scraped
**Then** health omits `access_heat` and the series render as zero/empty

### Requirement: Placement hint only

Access heat SHALL NOT influence durability, consistency, placement target
selection, or wire protocols; it only orders cold-data shedding and join
migration above the existing safety invariants.

#### Scenario: Durability and safety invariants unchanged

**Given** access heat enabled
**When** a blob is shed
**Then** bytes leave only after the peer acknowledges them and drops still
honor the existing count/replica guards
