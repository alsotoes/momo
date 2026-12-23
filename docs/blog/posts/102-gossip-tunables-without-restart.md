---
title: "Gossip Tunables Without a Restart"
date: "2026-12-15T05:09:47Z"
draft: false
post_type: architecture
tags:
  - p2p
  - gossip
  - swim
  - observability
  - configuration
categories:
  - p2p
summary: "Gossip and SWIM timings were fixed at boot, so changing heartbeat, suspicion, or fanout meant a restart and membership reconvergence. An atomic tunables snapshot, bounded admin reload endpoint, and active-value telemetry let operators tune safely at runtime without wire changes."
artifacts: [{type: spec, path: openspec/changes/gossip-runtime-tunables-v1}, {type: adr, path: docs/adr/0152-gossip-runtime-tunables-v1.md}, {type: issue, id: "1449"}]
related: ["026-metrics-observability", "101-connection-capacity-from-buffers", "103-phi-accrual-without-guessing", "116-smaller-heartbeats-without-breaking-old-peers"]
difficulty: "intermediate"
pattern: "bounded-runtime-snapshot"
teaches:
  - "How to change running loop cadences without restarting goroutines"
  - "Why runtime tunables need bounds, atomic whole-snapshot updates, and no-op patches"
  - "Why an authenticated admin endpoint beats reloading by signal for a P2P control plane"
---

An operator running a WAN-stretched cluster wanted to slow SWIM down: the
default 1-second heartbeat and 5-second suspicion timeout were generating more
probe pressure than the links wanted. The config keys existed, so they edited
`momo.conf` and restarted one node. The node dropped out of the peer map,
rejoined, and the cluster spent a few seconds reconverging just to change a
timestamp.

Changing a gossip timeout should not cost membership. Adaptive gap 2.5 named
this: gossip and SWIM tunables sat in an immutable boot-time config, with no
runtime surface and no visibility into what values were actually active.

## The Real Problem

The gossiper runs three loops — heartbeat, ping, and suspicion — and each loop
created a `time.NewTicker(HeartbeatInterval)` once at startup. Heartbeats and
pings also read the immutable config directly for fanout, direct/indirect query
timeouts, and indirect helper count. The suspicion check read the configured
suspicion timeout as the base for its per-peer RTT-adjusted timeout.

That is clean, lock-free boot configuration. The missing piece was a way to
swap it safely while the loops were running. Any runtime update had to answer
four questions:

1. **Atomicity**: a heartbeat must not observe new fanout with a half-updated
   ping timeout, and an invalid value must not leave a partial update behind.
2. **Loop cadence**: changing the heartbeat interval must take effect without
   killing and restarting the loop goroutines (which would also disturb
   tickers, pings, and membership).
3. **Bounds**: runtime input is a trust boundary. A zero or one-millisecond
   interval would busy-spin; a huge fanout would flood peers.
4. **Auth and wire compatibility**: the mutation path must not be open on an
   exposed listener, and no RPC payload or membership rule may change.

## Why the Obvious Solutions Failed

**Reload the config file on SIGHUP.** The existing SIGHUP watcher belongs to
secrets reload and is only installed when secrets management is enabled; the
daemon does not retain a parsed config path for arbitrary reload. Reusing the
signal would tangle two concerns and add a second signal owner.

**Lock the config on every read.** A `sync.RWMutex` around `GossipConfig` would
put a lock in ping/ack/heartbeat paths just to guard reads that change rarely.
An atomic snapshot pointer keeps readers lock-free.

**Accept arbitrary values through an admin endpoint.** Unbounded runtime
mutations turn a typo into a cluster-wide busy loop or heartbeat storm. The
bounds are part of the feature, not an afterthought.

**Restart the gossip loops on change.** Stopping and restarting heartbeat/ping/
suspicion goroutines would reset timers and could drop in-flight ping state or
briefly stop suspicion checks — exactly the membership churn we wanted to avoid.

## The Solution

The change adds a bounded, versioned snapshot and a protected reload surface.

### 1. An immutable snapshot behind an atomic pointer

```go
type GossipTunables struct {
    HeartbeatInterval time.Duration
    SuspicionTimeout  time.Duration
    Fanout            int
    PingTimeout       time.Duration
    IndirectPingCount int
    Version           uint64
    Source            string
}
```

`Gossiper` initializes the snapshot from boot config (filling zero values from
the historical defaults, version 1, source `config`). Readers call
`Tunables()`, which atomically loads the pointer and returns a copy. Writers
serialize under a mutex to prevent lost updates, but readers never take that
lock.

`ApplyTunablesPatch(patch, source)` starts from the current snapshot, applies
only the non-nil fields of a JSON-friendly patch, validates the complete
candidate, and only then stores a new snapshot with `Version+1` and the new
source. An identical patch is a no-op. Any invalid field returns a
`syscall.EINVAL` naming the field and leaves the existing snapshot untouched.

Bounds are explicit:

| Field | Range |
|---|---|
| `heartbeat_interval_ms` | 10 – 60000 |
| `suspicion_timeout_ms` | 10 – 600000 |
| `ping_timeout_ms` | 1 – 60000 |
| `fanout` | 0 – 10 (0 = adaptive `ceil(ln N)`) |
| `indirect_ping_count` | 1 – 10 |

`RTTAlpha` stays boot-only, and the adaptive suspicion multipliers (`10×` RTT,
capped at `5×` base) remain code constants rather than configurable values —
the snapshot covers the boot-config tunables.

### 2. Resettable timer loop, no goroutine restart

Each gossip loop now runs a `runTunableLoop(work)` helper:

```go
timer := time.NewTimer(g.Tunables().HeartbeatInterval)
for {
    select {
    case <-g.done:
        return
    case <-g.tunablesChanged: // buffered notification from ApplyTunablesPatch
        if !timer.Stop() {
            select { case <-timer.C: default: }
        }
        timer.Reset(g.Tunables().HeartbeatInterval)
    case <-timer.C:
        timer.Reset(g.Tunables().HeartbeatInterval)
        work()
    }
}
```

A successful patch sends a non-blocking notification on a buffered channel, so
all three loops reset their timers to the new heartbeat interval within one
select. The goroutines keep running, pending pings stay in their map, and the
membership set is untouched. Send and suspicion paths read one snapshot per
operation, so a reload landing mid-pass cannot mix old and new timeouts. The
existing `adaptiveTimeout(peerID)` signature still works for tests; internally
it reads the snapshot base, with an explicit-base helper used by the suspicion
pass.

### 3. Protected admin reload endpoint

The admin listener already exposes `POST /reload-secrets` protected by
`requireMutationAuth` (bearer token when configured, loopback-only otherwise).
The same guard now protects `POST /reload-tunables`:

- Method other than `POST` → `405`.
- No gossiper/P2P installed → `404` (disabled no-op).
- Body capped at 4 KiB, JSON decoded with unknown fields rejected and trailing
  data refused; invalid bounds return `400` with `EINVAL`.
- Unexpected errors return `500`; success returns `200 Tunables reloaded`.
- Source is recorded as `admin` and the snapshot version increments.

The endpoint is registered even when P2P is disabled so a missing gossiper is a
clear `404`, while an exposed listener without an admin token still refuses
mutations with `403` through the existing auth middleware.

### 4. Active values are visible

The daemon installs a tunables provider on the metrics collector after boot.
`/health/detailed` includes:

```json
"gossip_tunables": {
  "heartbeat_interval_ms": 1000,
  "suspicion_timeout_ms": 5000,
  "ping_timeout_ms": 500,
  "fanout": 3,
  "indirect_ping_count": 3,
  "version": 2,
  "source": "admin"
}
```

`/metrics` emits six label-free gauges: heartbeat/suspicion/ping intervals in
seconds, fanout, indirect ping count, and snapshot version. Without a provider
all render as zero; the source string stays in health JSON rather than becoming
a Prometheus label, avoiding unbounded label cardinality.

## The Principle

> **Bounded Runtime Snapshot**
> When a running subsystem's boot configuration must change at runtime, put
> it behind one immutable, validated snapshot swapped atomically; readers load
> it lock-free, writers replace the whole thing with a version and source; and
> running loops reset their timers from a change notification instead of
> restarting goroutines. Bound every externally mutable field, reject invalid
> candidates with a field-named error before any mutation, make identical
> updates a no-op, and put the mutation behind the admin auth boundary.
>
> **Applies when**: the tunables are small, read frequently, written rarely,
> and changing them should not restart work or membership.
> **Doesn't apply**: large dynamic structures that need fine-grained locking;
> values that must stay immutable for wire/runtime compatibility; or state
> whose update must be coordinated across peers (that needs its own protocol
> and version negotiation).

## How We Verified

- Snapshot tests cover defaults, zero-config fallback, partial patch, source
  and version bump, identical-patch no-op, and invalid values (low/high
  heartbeat, zero suspicion/ping, negative/high fanout, zero/high indirect
  count) asserting `EINVAL` naming the field and zero mutation.
- A concurrency test runs four reader goroutines while applying 100 patches
  under the race detector, asserting every observed snapshot validates and the
  final version is 101.
- A running-gossiper test starts with a one-hour heartbeat, applies a 10 ms
  heartbeat patch, and observes a heartbeat sent shortly after without
  restarting the gossiper.
- Adaptive timeout tests prove a patched suspicion base drives the 10× RTT and
  5× cap logic.
- Server tests cover JSON patch decode (valid, unknown field, trailing data,
  empty, invalid bounds), endpoint `200`/`405`/`404`/`400`/`500`, the 4 KiB body
  limit, health include/omit, and metrics populated/zero.
- Existing gossip/SWIM tests run unchanged; `go test -race`, goleak, vet, and
  the linter pass.

## What Could Go Wrong (Failure Modes)

- **A too-short heartbeat** increases probe traffic; the 10 ms floor bounds
  the loop but a cluster with many nodes can still generate significant RPC
  load. Operators control it via the admin endpoint and can revert with another
  patch.
- **Patch racing with a suspicion pass**: the suspicion pass snapshots the
  timeout base once, so an update mid-pass applies on the next pass; this is
  intentional whole-pass consistency.
- **No persistence**: the snapshot is runtime-only; a restart returns to boot
  config (version 1, source `config`). Operators who need a permanent change
  update `momo.conf` and restart or reapply the patch.
- **Trailing JSON or oversized bodies**: both are rejected before apply; the
  decoder rejects unknown fields so typos fail loudly instead of silently
  doing nothing.
- **Nil gossiper** (P2P disabled): the endpoint returns `404`; no provider is
  installed and health omits the block.

## When NOT to Use This

Do not put wire-affecting protocol constants (message types, payload sizes,
version floors) behind a runtime patch endpoint; they need coordinated upgrade
semantics, not a local atomic swap. Do not expose mutable tunables on an
unauthenticated listener, and do not add a runtime patch for a value nobody
reads at runtime. If a knob needs multi-node consistency, build a replicated
configuration protocol instead of per-node admin patches.

## References / Dig deeper

- Specification: `openspec/changes/gossip-runtime-tunables-v1/`
- Architecture decision: `docs/adr/0152-gossip-runtime-tunables-v1.md`
- Sibling posts: [Metrics and Observability](/blog/posts/026-metrics-observability/), [Connection Capacity From Buffers](/blog/posts/101-connection-capacity-from-buffers/)
- Adaptive gap 2.5/Phase 4: `docs/REFERENCE/ADAPTIVE_GAPS.md`
- Protocol and configuration: `docs/REFERENCE/P2P.md`, `docs/ARCHITECTURE.md`, `docs/GUIDES/CONFIGURATION.md`, `conf/momo.conf`
- Standards: [docs/CORE/STANDARDS.md](../CORE/STANDARDS.md)
- Code: `src/p2p/tunables.go`, `src/p2p/gossip.go`, `src/server/metrics_exporter.go`, `src/server/daemon_runtime.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1449
