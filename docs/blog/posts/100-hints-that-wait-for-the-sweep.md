---
title: "Hints That Wait for the Sweep"
date: "2026-12-15T05:09:38Z"
draft: false
post_type: architecture
tags:
  - metadata
  - p2p
  - replication
  - observability
categories:
  - p2p
summary: "Metadata hints normally replay the instant a peer is ALIVE, but a missed transition fell back to a fixed five-minute sweep. A bounded cadence key, per-peer replay serialization, and pending-hint/lag telemetry make convergence observable and tunable without changing defaults."
artifacts: [{type: spec, path: openspec/changes/metadata-hint-replay-v1}, {type: adr, path: docs/adr/0149-metadata-hint-replay-v1.md}, {type: issue, id: "1446"}]
related: ["065-metadata-writes-that-need-a-majority", "026-metrics-observability"]
difficulty: "intermediate"
pattern: "bounded-sweep-cadence"
teaches:
  - "Why a missed event needs a bounded periodic fallback"
  - "How to tune sweep cadence without letting a config become a busy loop"
  - "Why replay work needs a per-peer in-flight guard"
---

A metadata replica was down for a short upload. The write still met quorum, so
the client got its acknowledgement and the coordinator stored a hint for the
missing replica. When the replica came back, SWIM reported it ALIVE, and the
hint should have replayed immediately. It did not — the ALIVE transition had
been missed (the node restarted, or the hook was not installed yet). The hint
then sat there until the fixed five-minute sweep came around, and nothing in
our metrics told us it was waiting.

That is not a correctness failure: the hint still replayed, and read repair
would also have converged the record eventually. It is a latency and
observability gap, and adaptive gap 2.1 called it out.

## The Real Problem

Hinted handoff makes metadata convergence resilient to transient replica
outages. The coordinator keeps the encoded replicate/delete RPC in a local
`metadata_hints` bucket keyed by peer and object name. When SWIM flips the peer
to ALIVE, the handler calls `ReplayMetadataHints(peer)` immediately and deletes
each hint only after the peer acknowledges it. Hints expire after an hour and
are capped at 4096 per peer.

The immediate path covers the normal case. The fallback path is a ticker that
calls `ReplayAllHints()` every five minutes, checking every pending peer that
is currently ALIVE. That ticker exists precisely for the missed-transition
case. Two problems came with it:

1. **The cadence was a constant.** If an operator knew a peer could return
   without a SWIM transition, they could not shorten the fallback. Five minutes
   was fixed in code, even though the metadata cache TTL around it was
   configurable in intent.
2. **The backlog was invisible.** There was no gauge for pending hints, no
   age/lag signal for the oldest hint, and nothing in the node health payload
   to say "three hints are waiting".

There was also a subtle race: the ALIVE hook and the periodic sweep could call
`ReplayMetadataHints` for the same peer at the same time. Replayed records are
idempotent, so this did not corrupt anything, but it wasted a round of RPCs and
made duplicate-send counters (nonexistent at the time) hard to reason about.

## Why the Obvious Solutions Failed

We considered deriving the sweep interval directly from a metadata cache TTL,
which is the cleanest conceptual answer. But the local metadata cache does not
exist yet: `[momofs] metadata_ttl` is deliberately refused at config load with
`ENOTSUP` (#1323) so operators are not misled by a key that would do nothing.
Deriving from a refused key would add a second inert knob.

A second option was to remove the bounded constant and let operators set any
interval they like. That invites an accidental busy loop (a one-second or
sub-second ticker hammering the hints bucket and the network) unless a floor is
enforced anyway. Once a floor exists, the whole thing is just a bounded config
key.

A third option was to make the replay hook more reliable and drop the sweep.
RAII-style hook installation and SWIM state persistence would reduce the
chances of a missed transition, but they cannot eliminate restarts, clock
skews, or code-upgrade windows. A periodic fallback remains the safety net.

## The Solution

The change has four small pieces: a bounded cadence key, a sweep that accepts
the resolved interval, a per-peer replay guard, and pending/lag telemetry.

### 1. One bounded config key with the historical default

`[momofs] metadata_hint_replay_seconds` is an integer in `[5, 3600]` with a
default of `300`. Absent or empty keeps five minutes. Out-of-range or
non-integer values fail configuration load with `EINVAL` naming the key. The
existing `metadata_ttl` refusal stays exactly as it is.

```go
// The historical default stays 300s; the floor prevents a busy loop.
replay, err := optionalInt(section, "metadata_hint_replay_seconds", 300)
if err != nil {
    return ConfigurationMomofs{}, err
}
if replay < 5 || replay > 3600 {
    return ConfigurationMomofs{}, fmt.Errorf(
        "'metadata_hint_replay_seconds' must be in [5, 3600], got %d: %w",
        replay, syscall.EINVAL)
}
momofsCfg.MetadataHintReplaySeconds = replay
```

Programmatic configurations that bypass the parser are clamped to the same
bounds by the server resolver, so a zero or negative value falls back to five
minutes instead of producing a panic or a busy loop.

### 2. The sweep accepts the resolved cadence

The ticker no longer references a package constant. The server resolves the
configuration into a `time.Duration` and passes it to `startHintReplaySweep`.
The function still returns a channel that closes on shutdown so tests and
callers can prove the goroutine exited; a nil provider still returns an
already-closed channel without starting one.

The immediate ALIVE-triggered replay is untouched. Hint TTL (one hour) and the
per-peer cap (4096) are untouched. Only the fallback sweep's cadence changes.

### 3. Per-peer replay serialization

`MetadataRPCProvider` gains a small per-peer in-flight guard around
`ReplayMetadataHints`:

```go
// Only one replay may be active per peer. The ALIVE hook and the sweep
// ticker may both fire for the same peer; skipping the second avoids
// interleaving duplicate sends. Other peers stay independent.
func (m *MetadataRPCProvider) tryBeginReplay(peer int32) bool {
    m.replayMu.Lock()
    defer m.replayMu.Unlock()
    if m.replaying == nil {
        m.replaying = make(map[int32]struct{})
    }
    if _, busy := m.replaying[peer]; busy {
        return false
    }
    m.replaying[peer] = struct{}{}
    return true
}
```

The guard is released with `defer` even when replay fails to acknowledge, so a
failed attempt leaves hints stored and a later sweep can retry. A concurrent
call for a different peer is not blocked.

### 4. Pending hints and replay-lag telemetry

`CASStore.MetadataHintStats` scans the bounded `metadata_hints` bucket once per
scrape and returns the pending count and the oldest hint timestamp. The metrics
exporter emits two label-free series:

- `momo_metadata_hints_pending` — gauge of pending hints across all peers.
- `momo_metadata_hint_replay_lag_seconds` — age of the oldest pending hint in
  seconds (0 when there are none).

Both render as zero without a storage provider so dashboards stay valid.
`/health/detailed` gains an optional `metadata_hints` block with `pending`,
`oldest_unix_nano`, and `replay_lag_seconds`; the block is omitted when the
storage provider does not implement the stats method, keeping the response
backward-compatible.

## The Principle

> **Bounded Sweep Cadence**
> When a periodic fallback exists for a missed event, its cadence should be a
> bounded explicit knob with the historical default, and its backlog should be
> measured (count plus oldest age). Floor the knob to prevent a busy loop,
> clamp programmatic values, and serialize per-target work so the fast event
> path and the sweep path cannot duplicate the same attempt.
>
> **Applies when**: an event-driven repair path has a periodic safety net, the
> repair is idempotent, and operators can observe a backlog.
> **Doesn't apply**: when the fallback itself is expensive and already
> throttled by a shared quota; or when there is no meaningful "oldest item"
> lag to report.

## How We Verified

- Config tests cover the absent default (300), a valid override (60),
  out-of-range (4, 3601, 0, negative), and non-integer values; the
  `metadata_ttl` `ENOTSUP` refusal test remains unchanged.
- Cadence-resolution tests cover the zero default, negative default,
  floor/ceiling clamps, and configured values.
- Sweep tests use a fake replayer to prove the ticker invokes
  `ReplayAllHints` repeatedly at a short interval, exits cleanly on cancel,
  and starts no goroutine for a nil provider. Existing p2p tests prove a
  missed ALIVE transition replays and clears the hint when the peer is ALIVE.
- The per-peer guard test proves same-peer concurrency is skipped, another
  peer is not blocked, the guard is released after a failed replay, and hints
  remain stored on failure. The race detector exercises the concurrent access
  tests.
- Storage tests cover empty stats, multiple peers and timestamps, oldest
  selection, and deletion updating both values. Exporter tests cover populated
  and zero metrics and the `/health/detailed` include/omit behavior.

## What Could Go Wrong (Failure Modes)

- **A very short interval increases bucket scans.** The floor of 5 seconds
  bounds this; the hints bucket itself is capped by TTL and per-peer limits.
- **A missed transition still waits up to one sweep interval.** Shortening the
  interval to 5 seconds minimizes but never eliminates the window; immediate
  ALIVE replay remains the primary path.
- **The stats scan is O(n) over the hints bucket at scrape time.** The bucket
  is bounded by TTL (1 h) and 4096 hints per peer; scrape-time cost is
  acceptable for an administrative endpoint and never touches the hot path.
- **A panicking replayer or RPC still must not take down the sweep.** The
  existing recover guard stays in `ReplayAllHints` and the sweep goroutine.
- **Per-peer serialization can skip a sweep pass.** If an ALIVE hook replay is
  already running for that peer, the sweep returns immediately; the active
  replay already owns that peer's hints, so no durable work is lost.

## When NOT to Use This

Do not add a bounded knob and backlog gauges to every periodic task by rote. If
the task must run at its fixed frequency to preserve ordering or safety, keep
it fixed and make only the backlog observable. A historical default is worth
preserving only when the new key changes nothing for existing deployments; if
you cannot express a safe floor and ceiling, leave the cadence hardcoded.

## References / Dig deeper

- Specification: `openspec/changes/metadata-hint-replay-v1/`
- Architecture decision: `docs/adr/0149-metadata-hint-replay-v1.md`
- Sibling posts: [Metadata Writes That Need a Majority](/blog/posts/065-metadata-writes-that-need-a-majority/), [Metrics and Observability](/blog/posts/026-metrics-observability/)
- Adaptive gap 2.1: `docs/REFERENCE/ADAPTIVE_GAPS.md`
- Architecture and protocol docs: `docs/ARCHITECTURE.md` (§4j), `docs/REFERENCE/P2P.md`
- Configuration: `docs/GUIDES/CONFIGURATION.md` (`[momofs]`), `conf/momo.conf`
- Standards: [docs/CORE/STANDARDS.md](../CORE/STANDARDS.md)
- Code: `src/server/version_replication.go`, `src/p2p/metadata_hints.go`, `src/storage/metadata_hints.go`, `src/server/metrics_exporter.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1446
