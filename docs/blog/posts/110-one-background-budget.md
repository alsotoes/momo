---
title: "One Budget for Background Recovery"
date: "2026-12-15T05:09:52Z"
draft: false
post_type: architecture
tags:
  - qos
  - scrub
  - rebuild
  - recovery
categories:
  - storage
summary: "Add an opt-in shared recovery QoS scheduler: per-class ops/byte token buckets, a bounded concurrency semaphore, cancellation-aware waits, and foreground latency/disk pause with hysteresis for scrub and rebuild."
artifacts: [{type: spec, path: openspec/changes/recovery-qos-v1}, {type: adr, path: docs/adr/0157-recovery-qos-v1.md}, {type: issue, id: "1439"}]
related: ["109-read-quorum-when-any-is-not-enough", "111-raw-backend-reuses-deleted-extents"]
difficulty: "intermediate"
pattern: "shared-background-budget"
teaches:
  - "Why one shared scheduler beats per-feature caps"
  - "How hysteresis avoids pause/resume flapping"
  - "Why zero/default must preserve old behavior"
---

Scrub, rebuild, rebalance, and future EC repair all move bytes in the
background. Separate limits mean one noisy path can starve foreground traffic
through a gap in another. A single shared, bounded scheduler gives them one
budget and one pause rule.

## The Real Problem

Scrub had no rate limit and rebuild was bounded only by worker count, while
rebalance had its own token bucket. Foreground pressure could not pause
background work, and there was no shared telemetry for throttling state.

## The Tempting Wrong Answers

**Pause on every sample above a threshold.** One spike would flap pause/resume.
Hysteresis is needed: pause at a high mark, resume only at a lower mark.

**Make limits mandatory.** Default behavior must stay unchanged; zero rates and
zero concurrency mean unlimited, and `enabled` defaults to false.

**Spawn a goroutine per wait.** Waits are bounded loops with timers and context
cancellation; no goroutine explosion, no leaks.

**Ignore burst sizes larger than the bucket.** A 21-op wait with a 20-op burst
would loop forever if treated as one chunk; waits consume bounded chunks.

## The Solution

`[recovery_qos]` is optional and disabled by default. When enabled:

- **Per-class token buckets** for `scrub` and `rebuild` (ops/sec and bytes/sec),
  with an `ec` class seam for future erasure-coded repair.
- **Bounded concurrency** via a semaphore (`max_concurrency`, 0 unused).
- **Foreground pressure hysteresis**: pause when disk >= `disk_pause_percent` or
  latency >= `pause_latency_ms`; resume only when disk is below the disk mark
  and latency <= `resume_latency_ms`.
- **Cancellation-aware waits** and bounded waits; no new goroutines.
- **Scrub and rebuild integration**: each blob waits for its class budget and
  acquires a concurrency slot; defaults add no scheduling cost when disabled.
- **Telemetry**: `momo_recovery_qos_paused`, `_throttled_total`, `_waits_total`,
  `_active`, plus an optional `/health/detailed` `recovery_qos` block.

## The Principle

> **Give background recovery one bounded budget and pause it under foreground
> pressure with hysteresis; keep the default unlimited and off.**
>
> **Applies when**: background maintenance competes with foreground I/O.
> **Doesn't apply**: foreground requests, write durability paths, or setups
> without pressure signals.

## How We Verified

- Config defaults, valid overrides, and invalid negative/resume>pause bounds
  (`EINVAL`).
- Scheduler tests cover disabled nil safety, invalid rates, rate-limited wait
  with burst chunking, concurrency acquire/release and cancellation, pause
  hysteresis between thresholds, disk pause, and stats counters.
- Build, vet, gofmt, linter, and documentation validators pass.

## What Could Go Wrong (Failure Modes)

- **Overly tight caps.** Recovery slows; raise rates or disable QoS.
- **Flapping.** Hysteresis requires dropping to resume latency before resuming.
- **Stuck waits.** Context cancellation exits waits; pause loops poll at 50ms.
- **Defaults changed.** Disabled/zero preserves historical behavior; no-op
  waits at the call sites when disabled.

## When NOT to Use This

Keep defaults unless background recovery demonstrably competes with foreground
traffic; on single-node installs with no foreground latency pressure, adding
limits only slows repair.

## References / Dig deeper

- Specification: `openspec/changes/recovery-qos-v1/`
- Architecture decision: `docs/adr/0157-recovery-qos-v1.md`
- Sibling post: [Read Quorum: When Any Replica Is Not Enough](/blog/posts/109-read-quorum-when-any-is-not-enough/)
- Config and docs: `docs/GUIDES/CONFIGURATION.md` (`[recovery_qos]`), `docs/ARCHITECTURE.md` (§4g-bis-3), `conf/momo.conf`
- Standards: [docs/CORE/STANDARDS.md](../CORE/STANDARDS.md)
- Code: `src/storage/recovery_qos.go`, `src/storage/integrity.go`, `src/storage/rebuild.go`, `src/common/config.go`, `src/server/metrics_exporter.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1439
