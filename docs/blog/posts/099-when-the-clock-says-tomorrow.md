---
title: "When the Clock Says Tomorrow: Making the Skew Guard Observable"
date: "2026-12-15T05:09:41Z"
draft: false
post_type: architecture
tags:
  - replication
  - observability
  - metrics
  - correctness
  - sentinel
categories:
  - metrics
summary: "The ten-minute future-timestamp guard protects replication-mode updates from bad or hostile clocks, but refusals were invisible. Recording max observed skew, refusal count, and last refusal timestamp/source gives operators telemetry to fix time sources without weakening the guard."
artifacts: [{type: spec, path: openspec/changes/clock-skew-telemetry-v1}, {type: adr, path: docs/adr/0145-clock-skew-telemetry-v1.md}, {type: issue, id: "1447"}]
related: ["026-metrics-observability", "066-thresholds-that-learn", "101-connection-capacity-from-buffers"]
difficulty: "intermediate"
pattern: "observe-the-guard"
teaches:
  - "Why a correctness guard should stay fixed while its refusals become observable"
  - "How to expose per-node refusal context without unbounded metric labels"
  - "Why observed max skew is more useful than a single current value"
---

A cluster can be healthy, reachable, and completely unable to change its
replication mode. The usual cause is not a network partition or a bug in the
mode handler. It is a node whose clock is more than ten minutes ahead of the
others. Its updates are refused by a guard that exists to prevent a skewed or
hostile timestamp from freezing the cluster's mode forever.

That guard was doing its job silently. Logs said an update was ignored as
stale, duplicate, or beyond the clock skew. There was no number to chart, no
counter to alert on, and no record of which source sent the rejected update.
When operators see mysterious "mode did not change" reports, the first question
is always "whose clock is wrong?", and we had no telemetry to answer it.

## The Real Problem

Replication mode changes carry a logical timestamp. A node accepts an update
only when its timestamp is newer than the one it already holds. That ordering
prevents two re-broadcasts from looping forever. To keep one broken clock from
poisoning the sequence, updates stamped more than ten minutes in the future are
rejected outright.

This is a correctness barrier, not a tuning knob. Distributed lease systems and
true-time-order systems treat clock error as an input to safety, not a
preference. Loosening the ten-minute bound to make one bad node work would let
a skewed or malicious peer stamp a timestamp no honest update can beat and
freeze the cluster's mode for as long as the skew lasts. That would be worse
than the refusal it tries to avoid.

So the guard stays fixed. But invisibility has its own cost: operators cannot
distinguish a bad clock from a stale duplicate, cannot tell how far ahead the
offender was, and cannot find the source node to fix its NTP configuration.

## Why the Obvious Solutions Failed

We considered three alternatives before settling on telemetry.

**Make the guard configurable.** A `max_clock_skew` key would let an operator
raise the limit when a node misbehaves. It also gives every deployment a way to
quietly turn off a safety barrier instead of fixing the root cause. The issue
and prior analysis are explicit: keep the guard fixed and make the refusal
visible.

**Log more detail.** We already logged a refusal line, but logs are noisy and
hard to alert on. A counter is scrapeable; a max observed skew gauge shows
whether clock quality is drifting; a last-refusal timestamp and source in the
node's detailed health payload tells an operator where to look. None of that
requires changing the guard's decision.

**Expose the source as a Prometheus label.** Tempting, because dashboards love
labels. Remote addresses are unbounded, though: every ephemeral port creates a
new series, which is a cardinality leak (and a memory leak in Prometheus).
Source belongs in the per-node health JSON, where one value per node costs
nothing. The Prometheus series stay label-free.

## The Solution

The guard now records what it observes and refuses, without changing what it
decides. Three pieces work together.

### Record observations and refusals under the existing lock

`ReplicationState.applyAtFrom` already holds the state lock while it compares
timestamps. It updates a max-observed-skew value, a refusal counter, and the
last refusal time/source in the same critical section:

```go
// Positive future skew is recorded for every apply attempt, even when the
// update later applies. Recording the max reveals drifting NTP before the
// guard starts refusing.
if timestamp > 0 {
    if skew := time.Duration(timestamp - now.UnixNano()); skew > s.maxObservedSkew {
        s.maxObservedSkew = skew
    }
}
if timestamp > 0 && s.data.TimeStamp > 0 && timestamp <= s.data.TimeStamp {
    return s.data, false // stale/duplicate: not a clock-skew refusal
}
if timestamp > 0 && timestamp > now.Add(maxReplicationClockSkew).UnixNano() {
    s.skewRefusals++
    s.lastRefusalUnixNano = now.UnixNano()
    s.lastRefusalSource = sanitizeRefusalSource(source)
    return s.data, false
}
```

The ordering checks and the ten-minute constant are untouched. The source
recorded for the control path is the authenticated remote address; it is
sanitized and bounded to 128 bytes so health output stays safe.

### Export scrapeable metrics with bounded cardinality

`MetricsCollector` gains a telemetry provider installed by the daemon runtime.
Each scrape emits three label-free series:

- `momo_replication_clock_skew_seconds` — maximum positive future skew seen
  on a replication-mode update, in seconds.
- `momo_replication_clock_skew_refusals_total` — updates refused because their
  timestamp was beyond the guard.
- `momo_replication_clock_skew_last_refusal_timestamp_seconds` — Unix time of
  the most recent skew refusal.

Without a provider (embedded collectors and tests), the series render as zero
so dashboards stay valid. The source address is intentionally absent from the
Prometheus output; it is not a bounded label.

### Add a structured health block

`/health/detailed` gains a `replication_clock_skew` object when the provider is
installed:

```json
"replication_clock_skew": {
  "max_observed_skew_seconds": 660,
  "refusal_count": 1,
  "last_refusal_unix_nano": 1700000000000000000,
  "last_refusal_source": "10.1.2.3:4567"
}
```

The block is omitted when no provider is installed, keeping the response
backward-compatible. The source is re-sanitized at render time so a provider
cannot inject control characters into the health output.

## The Principle

> **Observe the Guard; Don't Weaken It**
> When a correctness barrier rejects operations, keep the barrier fixed and
> make its decisions observable: what magnitudes it observed, how many
> operations it refused, and when/where the last refusal came from. Put
> high-cardinality context (remote addresses) in per-node health JSON, not in
> Prometheus labels. Never make a safety threshold configurable just to silence
> repeated refusals.
>
> **Applies when**: the guard protects ordering, durability, or security; the
> refusal is rare enough to be an anomaly; operators can fix the root cause
> (NTP, misconfigured peer) with better telemetry.
> **Doesn't apply**: legitimate workloads routinely exceed the threshold and
> need a real tunable bound; a max-only gauge would not tell the whole story.

## How We Verified

- Unit tests drive `applyAtFrom` with future timestamps inside and beyond the
  guard, asserting the max observed skew is monotonic, the refusal counter
  increments, and the last refusal timestamp and sanitized source are recorded.
- Stale updates are asserted not to increment the skew refusal count, preserving
  the distinction between ordering rejection and clock-skew refusal.
- A sanitization test feeds a control byte and an overlong source, checking the
  stored value contains no NUL byte and stays within 128 bytes.
- Exporter tests assert populated series, zero series without a provider, and
  that the source address never appears in `/metrics`.
- Detailed-health tests assert the JSON block is present with populated values
  and omitted without a provider; the provider's dirty source is sanitized at
  render time.
- The handler test sends a future timestamp through the mode-change control
  path and confirms the authenticated remote address becomes the refusal
  source. All existing guard tests run unchanged, including the race suite.

## What Could Go Wrong (Failure Modes)

- **The max is cumulative and never decays.** `max_observed_skew_seconds` shows
  the worst skew since process start, not the current one. A restarted node
  resets it; that is deliberate because the series is a diagnostic, not a
  threshold alarm.
- **A source string can be long.** The stored source is truncated to 128 bytes.
  A normal `host:port` fits easily; a malformed value cannot bloat health JSON.
- **Prometheus has no source breakdown.** That is the point of bounded
  cardinality. Use `/health/detailed` on the affected node (or correlate its
  scrape) to find the source.
- **The guard remains strict.** A badly skewed node still cannot drive mode
  changes. The fix is to correct its clock, not to raise the limit.

## When NOT to Use This (Boundaries)

Do not make every safety guard emit a full telemetry surface. Add this pattern
when a guard refuses operations that operators will inevitably ask about and
when the refusal reason is actionable. If a constraint is genuinely a per-
deployment tuning choice (for example a timeout that depends on WAN latency),
expose a bounded config key instead rather than hardcoding it and graphing the
rejections.

## References / Dig deeper

- Specification: `openspec/changes/clock-skew-telemetry-v1/`
- Architecture decision: `docs/adr/0145-clock-skew-telemetry-v1.md`
- Sibling posts: [Metrics and Observability](/blog/posts/026-metrics-observability/), [Thresholds That Learn](/blog/posts/066-thresholds-that-learn/)
- Adaptive gap 2.2: `docs/REFERENCE/ADAPTIVE_GAPS.md`
- Architecture: `docs/ARCHITECTURE.md` (§4g-bis and §7b), `docs/REFERENCE/P2P.md`
- Error semantics and operator guidance: `docs/REFERENCE/ERROR_CODES.md`, `docs/GUIDES/CONFIGURATION.md`
- Engineering standards: [docs/CORE/STANDARDS.md](../CORE/STANDARDS.md)
- Code: `src/server/replication_state.go`, `src/server/metrics_exporter.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1447
