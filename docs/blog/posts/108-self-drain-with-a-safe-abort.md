---
title: "Self-Drain With a Safe Abort"
date: "2026-12-15T05:09:52Z"
draft: false
post_type: architecture
tags:
  - apoptosis
  - server
  - health
  - placement
categories:
  - p2p
summary: "Add opt-in hysteresis-based self-drain: bounded health sampling, sustain_samples and cooldown, draining state that rejects new writes while reads continue, bounded placement migration, gossip drain advertisement, and fail-safe abort on bad telemetry or timeout."
artifacts: [{type: spec, path: openspec/changes/auto-drain-v1}, {type: adr, path: docs/adr/0151-auto-drain-v1.md}, {type: issue, id: "1450"}]
related: ["107-compress-before-encrypt", "109-read-quorum-when-any-is-not-enough"]
difficulty: "intermediate"
pattern: "apoptosis-self-drain"
teaches:
  - "Why hysteresis and cooldown prevent a struggling node from flapping"
  - "How draining keeps reads alive while new writes stop"
  - "Why migration failure must unmark drain and abort safely"
---

A node that fails hard takes durability and availability with it. A node that
drains gracefully removes itself from new placement, moves its data, keeps
serving reads, and exits cleanly. The hard part is knowing when to trigger and
how to abort safely when the trigger was wrong.

## The Real Problem

Manual drain configuration and placement migration existed, but health-triggered
self-drain did not. A node under disk, memory, goroutine, or latency pressure
kept accepting writes and placement until it failed.

## The Tempting Wrong Answers

**Exit on the first bad sample.** One transient spike would kill a healthy node
and trigger unnecessary migration.

**Drain without a timeout.** A stuck peer would leave the node half-drained
forever.

**Keep placement active while draining.** Peers would keep sending data to a
node trying to leave.

**Ignore contradictory telemetry.** NaN, negative values, or a failed sample
must reset the streak, not look like pressure.

## The Solution

### Bounded signals and hysteresis

`[auto_drain]` is optional and disabled by default. The sampler reads four
bounded signals: disk percentage, host memory percentage, goroutine count, and
average request latency (threshold `0` disables latency). The policy requires
`sustain_samples` consecutive unhealthy samples before triggering; a healthy or
invalid sample resets the streak. After an aborted drain, `cooldown_seconds`
suppresses retries.

### Drain state vs read serving

On trigger the node sets draining and marks its placement node drained. New
writes are rejected at the metadata-status stage, while reads continue through
the listener during migration. Placement excludes drained nodes immediately,
and bounded gossip `MsgDrain` (1-byte state) tells peers to update their local
placement map.

### Bounded migration and safe abort

Migration runs placement-rebalance passes under `timeout_seconds`. If a pass
fails or times out, the controller aborts fail-safe: clears draining and the
placement drained flag, counts the abort, and starts cooldown. Bytes remain
local, so nothing is lost. On success the listener closes and the accept loop
returns.

### Telemetry

`momo_auto_drain_triggers_total`, `_completed_total`, `_aborted_total`,
`momo_auto_drain_draining`, and `momo_auto_drain_consecutive_unhealthy` expose
state and counts; `/health/detailed` includes an `auto_drain` block only when
enabled.

## The Principle

> **Self-drain is a reversible state transition until migration finishes.**
> Sample bounded signals, require sustained evidence, stop new writes while
> keeping reads, exclude the node from placement, migrate under a timeout, and
> undo the state on any failure. Default it off.
>
> **Applies when**: placement can move blobs to peers and reads can outlive a
> draining node.
> **Doesn't apply**: single-node durability decisions, writes in flight, or
> untrusted health input without telemetry validation.

## How We Verified

- Config tests cover defaults, valid overrides, and every invalid bound with
  `EINVAL`.
- Controller tests cover hysteresis (third sample triggers), healthy reset,
  invalid/contradictory sample reset, failed migration abort + cooldown, nil/
  disabled inertness, and status counters.
- Placement tests prove a drained node is never selected.
- Metrics/health tests cover counters, gauges, and optional block omission.
- Gossip tests cover valid/invalid drain-state payloads (`EBADMSG`).
- Build, vet, gofmt, linter, focused tests/race, and documentation validators
  pass.

## What Could Go Wrong (Failure Modes)

- **False positive trigger.** Hysteresis and cooldown bound it; aborts undo
  drain when migration cannot complete.
- **Migration timeout.** Abort clears drained and draining, keeping local bytes
  readable; cooldown prevents immediate retry loops.
- **Peer misses drain gossip.** Local placement excludes the node immediately;
  peers update on the next advertisement; a missed message delays peer-side
  exclusion but never loses data because blobs remain until pushed and dropped.
- **Contradictory telemetry.** NaN/Inf/negative samples or a failed sample
  reset the streak instead of triggering.

## When NOT to Use This

Keep `enabled=false` when no peers can accept migrated blobs (single-node or
degraded cluster) or when host metrics are unreliable; manual `[daemon.N]
drain` remains the deterministic path.

## References / Dig deeper

- Specification: `openspec/changes/auto-drain-v1/`
- Architecture decision: `docs/adr/0151-auto-drain-v1.md`
- Sibling post: [Compress Before Encrypt, and Never Trust the Header](/blog/posts/107-compress-before-encrypt/)
- Docs: `docs/GUIDES/CONFIGURATION.md` (`[auto_drain]`), `docs/ARCHITECTURE.md` (§4g-bis-2), `conf/momo.conf`
- Standards: [docs/CORE/STANDARDS.md](../CORE/STANDARDS.md)
- Code: `src/server/auto_drain.go`, `src/server/daemon_runtime.go`, `src/common/crush.go`, `src/p2p/types.go`, `src/p2p/gossip.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1450
