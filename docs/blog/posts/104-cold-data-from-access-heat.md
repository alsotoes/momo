---
title: "Cold Data From Access Heat, Not Guesswork"
date: "2026-12-15T05:09:27Z"
draft: false
post_type: architecture
tags:
  - r11
  - rebalance
  - storage
  - observability
  - adaptive
categories:
  - storage
summary: "R11 shedding treated oldest write time as coldness, so an old but frequently read blob looked colder than a new unread one. An opt-in bounded 4096-bucket access-heat sketch records reads lock-free and orders shedding/join migration cold-first with oldest-write fallback, default-off and durability-neutral."
artifacts: [{type: spec, path: openspec/changes/access-heat-v1}, {type: adr, path: docs/adr/0070-access-heat-v1.md}, {type: issue, id: "1442"}]
related: ["062-stigmergic-disk-shedding", "026-metrics-observability", "105-load-redirect-one-verified-hop", "106-cooperative-cache-hint-not-replica"]
difficulty: "intermediate"
pattern: "bounded-access-sketch"
teaches:
  - "Why write age is a poor coldness proxy for read-heavy objects"
  - "How a fixed atomic bucket sketch gives lock-free access heat in ~32 KiB"
  - "Why default-off decay and fallback keep shedding safe"
---

When a node crossed its disk high-water mark, R11 shed the blobs with the
oldest write time. That is a reasonable first guess, but it can be wrong in
the worst direction: a long-lived object that is read constantly has an old
modification timestamp, while a freshly written blob nobody reads looks
younger. Under disk pressure the shedder could move the hot object and keep
the cold one.

Access heat closes that gap without asking every read to pay a lock or an
allocation.

## The Real Problem

Shedding needs an ordering: which local blob is least useful to keep? The old
implementation only had `BlobInfo.ModTime`. It had no read signal because the
read path is the hottest path in the system:
- native and S3 uploads/downloads share the storage core;
- adding a mutex-protected map keyed by blob hash would grow without bound and
  create lock contention;
- a persistent per-blob counter in BoltDB would turn every read into a write.

But a precise per-blob count is not actually required. Shedding only compares
candidates and prefers the cold ones; an approximate, bounded, lock-free sketch
is enough, as long as it is explicitly a placement hint and never a durability
or consistency input.

## Why the Obvious Solutions Failed

**Unbounded map of hash to counter.** Every blob ever read would allocate an
entry; memory grows with the working set and the map needs a mutex on the hot
path. That violates the bounded-allocation and lock-free read constraints.

**Persist exact heat per object in BoltDB.** Each read becomes a metadata write
and fsync/commit pressure; heat is ephemeral value with no durability meaning.

**Make heat the default.** Existing deployments expect oldest-write ordering;
changing it silently would alter shed choices after upgrade. Defaults must
preserve current behavior, with the new signal behind a config flag.

**Sort only by heat with no tie-break or fallback.** Many blobs share zero heat
(never read, or sketch disabled). Without oldest-write fallback the order would
be arbitrary; without bounded decay, ancient reads would dominate forever.

## The Solution

### 1. A fixed atomic sketch on the read path

The storage core owns a fixed table of 4096 atomic counters (~32 KiB). A blob
hash maps to one bucket with FNV-1a over the hash string. When heat tracking is
armed, a successful `Get` records one observation:

```go
func (s *CASStore) RecordAccess(hash string) {
    t := s.heat.Load()
    if t == nil || hash == "" {
        return
    }
    t.counters[accessHeatIndex(hash)].Add(1)
}
```

The disabled path is a nil atomic pointer load; the armed path is one atomic
increment. No map, no mutex, no allocation. Bucket collisions are accepted:
4096 buckets bound memory and still separate hot from cold in practice; the
sketch is a hint, not an exact meter.

### 2. Default-off config and safe fallback

`[rebalance] access_heat_enabled` defaults to `false`. When enabled and armed,
the rebalance loop and join migration sort blobs by heat ascending, tie-breaking
on oldest `ModTime`. When disabled (or if heat is unknown) ordering falls back
to the historical oldest-write sort unchanged. An invalid boolean fails load
with `EINVAL` naming the key.

### 3. Decay and cleanup

Each rebalance evaluation halves every bucket when heat is enabled, so old
accesses fade instead of dominating forever. This is approximate under
concurrent reads and documented as such. When a blob is dropped by shedding,
GC cleanup, or scrub quarantine, its bucket is cleared and an eviction counted
as `hot` (observed access > 0) or `fallback` (no observed heat). Memory is fixed
regardless of cleanup, so cleanup only improves signal quality and telemetry.

### 4. Telemetry

The storage stats provider exposes heat stats to the existing admin surfaces:

- `/health/detailed` `access_heat`: enabled, bucket capacity, buckets used,
  total observations, hot/fallback evictions.
- `/metrics`: `momo_access_heat_enabled`, `momo_access_heat_buckets_used`,
  `momo_access_heat_observations_total`,
  `momo_access_heat_evictions_hot_total`,
  `momo_access_heat_evictions_fallback_total`.

Without a provider the health block is omitted and the series render as zero.
All existing R11 safety invariants stay in force: a blob is pushed and
acknowledged before the local copy drops, placement still containing this node
never sheds, and single-node clusters never shed.

## The Principle

> **Bounded Approximate Heat for Cold-Ordering**
> When a lifecycle decision needs "is this still used?", a fixed atomic bucket
> sketch updated on the read path gives a lock-free, allocation-free, bounded
> signal. Order by the sketch (with a deterministic tie-break), decay it
> periodically, clear buckets on deletion, fall back to the old ordering when
> disabled or unknown, and keep it explicitly a placement hint — never a
> durability or consistency input.
>
> **Applies when**: the decision is relative ordering of many items; approximate
> signal is enough; the read path cannot afford locks or allocations.
> **Doesn't apply**: when billing/accounting needs exact per-object counts; or
> when colliding buckets could change a safety decision rather than a preference.

## How We Verified

- Storage tests cover disabled no-op behavior and zero stats, record/decay/
  clear, `Get` recording then `DropBlob` clearing with one hot eviction, and
  bucket bounds under 4× bucket-capacity observations. A benchmark measures
  `RecordAccess` allocations.
- Config tests cover default false, explicit true, and invalid boolean
  rejection naming `access_heat_enabled`.
- Rebalance tests prove a hot oldest-written blob is retained while cold blobs
  are shed first, disabled heat falls back to oldest-write ordering, and
  unknown/zero heat ties break on oldest ModTime.
- Health and metrics tests cover populated values and zero/omit behavior when
  the provider lacks heat stats.
- Existing rebalance, GC, scrub, and storage tests run unchanged; race tests,
  vet, gofmt, and the linter pass.

## What Could Go Wrong (Failure Modes)

- **Bucket collisions.** Several blobs share a bucket and get one shared count;
  a hot blob can protect a colliding cold blob or vice versa. This is
  acceptable for a hint; increase bucket count only if measured mis-shedding
  occurs.
- **Restart loses heat.** The sketch is in-memory; after restart every blob
  starts at 0 and falling back to oldest-write. Documented as acceptable loss.
- **Decay races.** Halving stores approximate values while reads increment;
  a read can be lost during decay. The next reads restore heat and the ordering
  remains safe.
- **GC/scrub collisions.** Clearing a bucket may reset a colliding blob's
  heat; it only makes that blob look colder until read again.
- **Enabled without rebalance.** Heat only records when the store is armed via
  the daemon path (`[rebalance] enabled` + `access_heat_enabled`); direct
  `EnableAccessHeat` remains a test/embedding seam.

## When NOT to Use This

Do not use access heat as a durability input, for exact billing or quota
accounting, or to decide whether a replica can be dropped without a verified
survivor. Do not enable it expecting persistence across restarts. If an exact
per-object access history is required, that needs a separate durable design
with its own write-amplification budget.

## References / Dig deeper

- Specification: `openspec/changes/access-heat-v1/`
- Architecture decision: `docs/adr/0070-access-heat-v1.md`
- Sibling posts: [Shedding Load Without a Coordinator](/blog/posts/062-stigmergic-disk-shedding/), [Metrics and Observability](/blog/posts/026-metrics-observability/)
- Architecture and configuration: `docs/ARCHITECTURE.md` (§4g-bis), `docs/GUIDES/CONFIGURATION.md` (`[rebalance]`), `conf/momo.conf`
- Adaptive gaps: `docs/REFERENCE/ADAPTIVE_GAPS.md`
- Standards: [docs/CORE/STANDARDS.md](../CORE/STANDARDS.md)
- Code: `src/storage/access_heat.go`, `src/storage/storage.go`, `src/server/rebalance.go`, `src/server/metrics_exporter.go`, `src/common/config.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1442
