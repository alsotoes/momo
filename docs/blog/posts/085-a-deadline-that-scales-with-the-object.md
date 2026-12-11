---
title: "A Deadline That Scales With the Object"
date: "2026-12-11T16:47:02Z"
draft: false
post_type: architecture
tags:
  - configuration
  - durability
  - server
categories:
  - transport
summary: "Replica forwarding waited a flat 30 seconds. That worked when objects were small; at 5 TiB it fails large uploads that succeeded locally. The wait now scales with object size, capped, with the old floor as the default."
artifacts:
  - {type: spec, path: openspec/changes/forward-deadline-v1}
  - {type: adr, path: docs/adr/0121-forward-deadline-v1.md}
  - {type: issue, id: "1419"}
related: ["084-admission-does-not-know-your-hardware", "086-gossip-needs-its-own-timeouts"]
difficulty: "intermediate"
pattern: "policy-with-bounds"
teaches:
  - "Why a fixed timeout cannot describe a size-dependent transfer"
  - "How to scale a deadline without letting a hung peer block forever"
  - "Why the floor must preserve the old behavior"
---

The data path stored the object locally, forwarded replicas, then waited.
Thirty seconds, fixed. For a small object on a LAN that is generous. For a
1 GiB replica over a 20 MB/s link it is a guaranteed failure: the bytes need
about 51 seconds, the wait gives up at 30, and the client is told the upload
failed even though the local store holds it.

## The formula

The forwarding deadline is now:

```
wait = base + object_size / min_rate
```

with a cap. Defaults are a 30-second base, 10 MiB/s, and a 600-second cap.
A 100 MiB object waits 40 seconds; 1 GiB waits about 132; 10 GiB hits the
cap. Below roughly 300 MiB the result is the old 30 seconds.

The rate is not a promise about the network. It is the slowest rate at which
we are willing to keep waiting before declaring the forwarding hopeless. The
cap keeps that willingness finite.

## Stalls are still detected by the connection

Scaling a total deadline is only safe because the forwarding connection has
its own dial and idle timeouts. A peer that stops reading trips the idle
deadline quickly; the size-based bound is the backstop for a peer that trickles
just fast enough to look alive while never finishing.

Without that separation, a 5 TiB object at one byte per 29 seconds would hold a
handler for years. The cap and the idle timeout make that impossible.

## Knobs and defaults

```ini
[server]
replication_forward_timeout = 30      # base seconds
replication_forward_min_rate = 10     # MiB/s, 0 disables scaling
replication_forward_max_timeout = 600 # cap seconds
```

Invalid combinations fail at load: a non-positive base, a negative rate, or a
cap below the base. An operator with very large objects raises the cap; an
operator who wants the old fixed wait sets the rate to zero.

## What this does not change

Forwarding is still synchronous, the write-quorum gate is unchanged, and the
upload's absolute data-transfer deadline is separate. This change only stops
the replica wait from declaring a healthy large transfer dead.

## Verification

- Deadline math is pinned for 0, 100 MiB, 1 GiB, the cap, scaling-off, and the
  zero-config legacy fallback.
- A tracker test proves the per-job deadline is the one that fires.
- Config tests cover defaults, overrides, and each rejected combination.
- The full suite stays green because small objects keep the 30-second wait.

## Failure modes

- **Raising the cap without checking the idle timeout** can turn a dead peer
  into a long handler wait. Keep the connection idle timeout below the cap.
- **Setting a very high minimum rate** returns to the original problem: the
  deadline stops scaling before the object is large.
- **Treating the deadline as a throughput guarantee** misleads capacity
  planning; it is a failure bound, not a target.

## References / Dig deeper

- Spec: `openspec/changes/forward-deadline-v1/`
- ADR: `docs/adr/0121-forward-deadline-v1.md`
- Issue: [#1419](https://github.com/alsotoes/momo/issues/1419)
- Umbrella: [#1403](https://github.com/alsotoes/momo/issues/1403)
- Code: `src/server/deadlines.go`, `src/server/daemon_runtime.go`
