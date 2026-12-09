---
title: "Replicas That Share a Rack: Detecting Failure-Domain Drift Without a Global Map"
date: "2026-11-07T19:22:29Z"
draft: false
post_type: architecture
tags:
  - crush
  - p2p
  - replication
  - sentinel
categories:
  - durability
summary: "Placement spreads new writes across failure domains, but repaired or shed replicas can drift back onto one rack. The obvious fix — a global per-blob location map — goes stale exactly when it matters, so Momo asks peers the one question that is always current: do you have this blob?"
artifacts:
  - {type: spec, path: openspec/changes/r11-stigmergic-rebalance}
  - {type: adr, path: docs/adr/0072-r11-stigmergic-rebalance.md}
  - {type: issue, id: "1260"}
related: ["019-r1-failure-domain-placement", "062-stigmergic-disk-shedding", "020-r2-degraded-read-self-heal"]
difficulty: "intermediate"
pattern: "live-presence-probe"
teaches:
  - "Why the intended placement set is not the live replica set"
  - "Why a persisted location record drifts the same way the data does"
  - "How a presence probe plus a count guard keeps failure-domain migration safe"
---

New writes are easy to keep tidy. CRUSH spreads the replica set across failure
domains (`rack-a`, `rack-b`, `rack-c`), so a rack losing power costs at most one
copy. The messy part is everything that happens *after* the write: a repair here,
a disk-pressure shed there, a join migration somewhere else. Each move is locally
correct, yet the live copies can end up sharing a domain that placement would
never have chosen.

## The real problem

`Placement()` answers "where *should* the replicas be". It does not answer "where
*are* they". After repairs, sheds, and migrations the two diverge. A maintenance
pass that wants to detect "two copies on one rack" needs the second question, and
Momo had no way to ask it.

## Why the obvious solution failed

The first design was a persistent per-blob location record: a BoltDB bucket
mapping each blob hash to the node IDs that hold it, kept current on every push,
drop, and repair.

```go
// First attempt: keep a replicated location record per blob.
// REJECTED: maintaining it is the same distributed problem it is meant to solve.
type BlobLocationRecord struct {
    Hash  string   `json:"hash"`
    Nodes []int32  `json:"nodes"`
}
```

Two reasons to walk away:

1. **It drifts.** A record that must be updated on push, drop, and repair has the
   same failure modes as the data it describes. Miss one hook and the "ground
   truth" is a lie — and it is a lie that looks authoritative.
2. **It hides a count bug.** While reading the shed path we found that it pushed
   to any placement peer and then dropped the local copy. `Push` is a no-op when
   the peer already holds the blob, so that drop could *reduce the replica count*.
   A location record would have papered over the symptom; the bug still needed a
   direct fix.

## The solution: ask, don't record

A peer already knows what it holds. So the migration pass asks, live, with a
tiny request/response RPC that moves no bytes:

```go
// src/p2p/blob_presence.go — request carries a hash, response carries a bool.
type hasBlobRequest struct {
    RequestID uint64 `json:"request_id"`
    Hash      string `json:"hash"`
}

type hasBlobResponse struct {
    RequestID uint64 `json:"request_id"`
    Has       bool   `json:"has"`
    Error     string `json:"error,omitempty"`
}
```

The responder answers from its own store, using the cheap backend presence seam
and falling back to opening the blob:

```go
// src/storage/rebalance_blobs.go
func (s *CASStore) BlobExists(hash string) (exists bool, err error) {
    defer common.RecoverErr("CASStore.BlobExists", &err)
    if p, ok := s.blobs.(blobPresence); ok {
        return p.BlobExists(hash) // backend answers without reading bytes
    }
    rc, gerr := s.blobs.GetBlob(hash)
    if gerr != nil {
        return false, nil
    }
    _ = rc.Close()
    return true, nil
}
```

The rebalance pass probes **every eligible node**, not just the current placement
set — after drift, the holder may be someone placement no longer names:

```go
// src/server/rebalance.go
holders, err := r.liveHolders(ctx, hash)
if err != nil {
    return false // unknown live set: acting could reduce the replica count
}
```

Then it migrates only the copy this node actually owns:

```go
// Add a replica in a domain that has none, then remove the local duplicate.
// Net replica count is unchanged; the domain spread improves.
if perr := r.pusher.Push(ctx, hash, target); perr != nil {
    return false
}
if derr := r.store.DropBlob(hash); derr != nil {
    return false
}
```

### The count guard

The same probe hardens ordinary disk shedding. Shed only to a peer that does
*not* already hold the blob:

```go
// src/server/rebalance.go — rebalanceCycle
if probe := blobProbe(); probe != nil {
    if present, perr := probe(ctx, int32(target), blob.Hash); perr != nil || present {
        continue // dropping here would reduce the replica count
    }
}
```

> **Pattern: Live Presence Probe**
> When a decision needs current reality, ask the owner of that reality instead of
> maintaining a copy of it. Cache the *decision inputs* only if probing is
> measurably too slow.
>
> **Applies when** the state lives on a reachable peer and changes at write time.
> **Doesn't apply** when a probe is a large scan, or when the owner can be offline
> and you still must decide; then you need replicated metadata, with its own
> consistency story.

## Failure modes and guards

- **Peer unreachable.** A probe error returns "unknown", and the pass does nothing.
  Treating an unanswered probe as "absent" would let a migration reduce the
  replica count.
- **No domain configured.** If every node's domain is empty, "concentration" is
  meaningless. `domainsConfigured` makes the pass a no-op.
- **No empty different-domain target.** If every other-domain node already holds
  the blob, there is nothing to improve; the pass is a no-op.
- **Probe cost.** Probing is O(blobs × nodes) per cycle, so the pass scans a
  bounded number of blobs per tick.

The count guard is the 🛡 Sentinel half of this change — refusing a drop that
would quietly lose a copy is defensive data safety in the same spirit as
[docs/CORE/STANDARDS.md](../../STANDARDS.md).

## Verification

- `TestDomainSpread_MigratesDuplicate` — two same-domain holders plus an empty
  different-domain node triggers exactly one migration to the empty node.
- `TestDomainSpread_NoTargetKeepsReplica` — a duplicate domain is left alone when
  no empty target exists; the local copy survives.
- `TestShed_DoesNotReduceReplicaCount` — shedding to an existing holder is
  refused; shedding to an empty peer proceeds and drops the local copy.
- `TestDomainSpread_NoDomainsNoOp`, `..._AlreadySpreadNoOp`, `..._ProbeErrorNoOp`
  cover the no-op paths.
- p2p round-trip, timeout, empty-hash, and context-cancel tests cover the probe.

All run under `-race` with `goleak`.

## When not to use this

Live probing assumes the peers holding replicas are reachable *now*. If the pass
must make decisions about offline nodes, or if the cluster is large enough that
O(blobs × nodes) probes per cycle dominate, a replicated location record becomes
the right tool — with the explicit consistency work that implies. At Momo's
current scale, asking is cheaper and always current.

## References / Dig deeper

- Spec: `openspec/changes/r11-stigmergic-rebalance/`
- ADR: `docs/adr/0072-r11-stigmergic-rebalance.md`
- Tracking issue: [#1260](https://github.com/alsotoes/momo/issues/1260)
- Code: `src/p2p/blob_presence.go` (HasBlob RPC), `src/server/rebalance.go`
  (`domainSpreadCycle`, count guard), `src/storage/rebalance_blobs.go`
  (`CASStore.BlobExists`)
- Prior art in this repo: `019-r1-failure-domain-placement`,
  `062-stigmergic-disk-shedding`

