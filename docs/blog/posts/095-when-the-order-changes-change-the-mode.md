---
title: "When the Order Changes, Change the Mode"
date: "2026-12-16T05:24:25Z"
draft: false
post_type: architecture
tags:
  - replication
  - correctness
  - adaptive
  - metrics
categories:
  - metrics
summary: "A ranker that reorders its list without switching the live mode is just a dashboard. Five runtime fixes connect order changes to actual mode switches, stop gossip sample inflation, decay only idle modes, report PrimarySplay failures honestly, and route server uploads by size bucket."
artifacts: [{type: spec, path: openspec/changes/replication-order-runtime-fixes-v1}, {type: adr, path: docs/adr/0143-replication-order-runtime-fixes-v1.md}, {type: issue, id: "1480"}]
related: ["093-warn-before-you-rewire", "094-let-every-node-teach-the-order", "096-peer-hops-are-not-primary-uploads", "098-size-buckets-cannot-route-primarysplay"]
difficulty: "advanced"
pattern: "reorder-must-act"
teaches:
  - "Why overwriting the order slice silently desynchronizes currentIndex"
  - "How cumulative digests become quadratic without per-peer deltas"
  - "Why idle-only decay and placement-accurate feedback matter in production"
---

The adaptive replication-order stack had good tests and a green pipeline, yet
a production experiment could still stay stuck on the degraded mode. The
ranker reordered its list, the controller kept claiming index zero was active,
and the live mode never moved. Four related defects sat beside it.

## The Real Problem

Five concrete runtime gaps:

1. `refreshOrder()` replaced `c.order` without recording which mode was actually
   active or switching to the promoted top mode. When host RAM/CPU stayed below
   the threshold, no other switch path fired, so the degraded mode persisted.
2. Gossip aggregation merged each peer's cumulative sample count every tick.
   Samples grew quadratically, swamping fresh evidence and defeating decay.
3. `Decay` reduced confidence for every mode, including a healthy mode handling
   live traffic, and had no way to probe a demoted mode after a link healed.
4. PrimarySplay feedback counted only connected communicators as `replicas`, so
   an offline placement peer could still yield `2 == 2` and `Success=true`; the
   client also dialed every daemon per upload.
5. `OrderForSize` had unit tests but nothing on the write path called it.

## Why obvious solutions failed

The first idea was to update `currentIndex` to follow the old active mode.
That keeps the gauge honest but leaves the controller stuck on the slow mode:
the old mode is now at index 1, `checkMetricsAndSwap` sees low host load, and
`applyFallback` at index 1 walks back only on timeout. The order change needs
to be allowed to switch the mode. We made that explicit with `promotion_policy`:
`promote_top` (default under `mode=auto`) switches subject to the durability
floor; `follow_active` keeps the mode and only realigns the index.

The second idea was to keep merging full digests but divide by ticks. That is a
guess. Per-peer last snapshots let us compute the exact sample delta; a counter
reset is treated as a fresh snapshot. Unchanged snapshots add zero.

The third idea was to decay the score directly. Scores are derived and get
recomputed on the next observation, so the decay would vanish. Instead decay
now touches only modes idle for the configured interval, reducing sample
confidence and pulling success/error toward neutral. An optional
`canary_interval_seconds`/`canary_mode` hook can probe a demoted mode; both
default off.

## The solution: make each signal describe reality

In `refreshOrder()` the active mode is captured before the order is replaced:

```go
active := c.order[c.currentIndex]
c.order = c.tracker.Order()
if active >= 0 && c.order[0] != active && policy != "follow_active" &&
	shouldSwitchMode(c.minFloor, c.order, 0, replFactor, clusterSize) {
	c.switchTo(0)
	return
}
```

Gossip deltas are computed per peer and mode using the previous snapshot map;
samples grow linearly. Idle decay checks `now.Sub(s.LastUpdated) >= decayEvery`.
The client computes placement length before dialing peers and passes that as
`replicas`; feedback dials only the initial target address. Server-coordinated
uploads pass `meta.Size` through `contextualMode`, which resolves
`OrderForSize(size)` when buckets are configured.

> **Pattern: Reorder Must Act**
> When a learner changes the order of options, make the active choice follow
> explicitly and make every aggregate consume deltas or snapshots correctly.
> **Applies when**: a controller separates a ranking list from the active
> mode, or merges distributed cumulative counters.
> **Doesn't apply**: purely observational rankings (warn mode intentionally
> does not act) or single-writer local counters where cumulative totals are the
> source of truth.

## Verification

- Metrics tests prove a degraded Chain is replaced by promoted PrimarySplay
  without RAM pressure, `follow_active` only realigns, and the canary hook
  switches on its interval.
- Gossip tests prove incremental samples add only the delta, unchanged
  snapshots add zero, and resets are handled.
- Decay tests prove active modes are untouched while idle modes decay.
- Client tests prove offline placement counts report `Success=false` and only
  the target daemon is dialed.
- Server tests prove small and large payloads route to different bucket winners
  while client-driven modes stay unchanged. Config tests cover defaults,
  overrides, and invalid values; the full suite, race, vet, gofmt, and lint
  pass.

## Failure modes and boundaries

- `promotion_policy=promote_top` may switch modes sooner after a reorder; the
  durability floor still gates it and operators who want manual control choose
  `follow_active` or `mode=warn`.
- Delta merging depends on monotonic peer sample counters; a reset is treated
  as a fresh snapshot rather than an error.
- Canary probing changes live mode briefly by design; it is off by default.
- Size buckets only affect server-coordinated modes because the native
  handshake negotiates mode before payload size is known; PrimarySplay is
  client-driven and unchanged.

## When NOT to use this pattern

Do not enable live promotion when you are still evaluating rankings in a
production cluster; use `warn` or `follow_active`. Do not compute deltas from
monotonic counters without handling resets, and do not apply size-bucket
routing to client-driven modes that the server does not control.

## References / Dig deeper

- Spec: `openspec/changes/replication-order-runtime-fixes-v1/`
- ADR: `docs/adr/0143-replication-order-runtime-fixes-v1.md`
- Issue: [#1480](https://github.com/alsotoes/momo/issues/1480)
- Related: [#1474](https://github.com/alsotoes/momo/issues/1474),
  [#1475](https://github.com/alsotoes/momo/issues/1475),
  [#1425](https://github.com/alsotoes/momo/issues/1425)
- Standards: [docs/CORE/STANDARDS.md](../../CORE/STANDARDS.md)
