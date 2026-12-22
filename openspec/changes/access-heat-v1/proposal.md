---
github_issue_id: 1442
github_issue_url: https://github.com/alsotoes/momo/issues/1442
github_issue_title: "feat(rebalance): track bounded access heat and use it for cold-data shedding"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium]
github_pr_id:
---
# Change: Bounded Access Heat for Cold-Data Shedding

**PR:** https://github.com/alsotoes/momo/pull/1502

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1442 (tracking)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)

## Why

R11 disk-pressure shedding uses oldest write time as the coldness proxy. That
mis-orders blobs that are old but frequently read versus new but unread. A
bounded, low-overhead read-access signal makes cold-data shedding prefer truly
cold blobs without weakening durability or adding locks to the hot path.

## What Changes

- `src/storage/access_heat.go` (new): fixed 4096-bucket atomic access-heat
  sketch (FNV-1a bucket index, ~32 KiB), `EnableAccessHeat`,
  `RecordAccess`, `AccessHeat`, `DecayAccessHeat`, `ClearAccessHeat`,
  `RecordHeatEviction`, and bounded `AccessHeatStats`. Approximate by design,
  ephemeral across restart, placement hint only.
- `src/storage/storage.go` / `rebalance_blobs.go` / `gc.go` / `integrity.go`:
  `CASStore.Get` records access after a successful blob open (nil-pointer load
  when disabled; one atomic add when armed, no allocation/locks); `DropBlob`
  and GC/quarantine deletion clear buckets and count hot/fallback evictions.
- `src/common/config.go` / `struct.go`: `[rebalance] access_heat_enabled`
  (default `false`, invalid boolean fails load with `EINVAL` naming the key).
- `src/server/rebalance.go` / `daemon_runtime.go`: arm the sketch when enabled;
  `rebalanceCycle` decays buckets once per evaluation and both shed and join
  migration sort least-accessed first with ModTime tie-break; disabled/unknown
  falls back to historical oldest-write ordering.
- `src/server/metrics_exporter.go`: `/health/detailed` optional `access_heat`
  block and gauges/counters `momo_access_heat_enabled`,
  `momo_access_heat_buckets_used`, `momo_access_heat_observations_total`,
  `momo_access_heat_evictions_hot_total`,
  `momo_access_heat_evictions_fallback_total` (zero/omitted without provider).
- Tests: config defaults/valid/invalid; sketch disabled no-op, record/decay/
  clear/stats, Get/Drop integration, bucket bounds, benchmark; rebalance hot
  retained/cold shed first, unknown oldest fallback, tie-break; metrics/health
  populated/zero/omit; existing rebalance tests unchanged; `-race`, goleak.
- Docs: ADAPTIVE_GAPS, ARCHITECTURE §4g-bis, CONFIGURATION `[rebalance]`,
  conf/momo.conf; ADR via `make adr-sync`; blog post 104 with bidirectional
  related links and STANDARDS link.

## Non-Goals

- No durable per-blob heat persistence and no new dependency.
- No change to durability, consistency, placement targets, or default
  oldest-write ordering when disabled.
- No per-object exact heat map (fixed sketch is the bounded design).

## Impact

Default behavior is unchanged (`access_heat_enabled=false`). Enabling it arms
a ~32 KiB lock-free sketch, makes shedding/join migration prefer cold blobs
with safe oldest-write fallback, and exposes heat/eviction telemetry.
