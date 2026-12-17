---
title: "Why We Do Not Use Two-Phase Commit"
date: "2026-12-17T22:59:30Z"
draft: false
post_type: architecture
tags:
  - durability
  - consistency
  - quorum
  - replication
categories:
  - durability
summary: "Momo coordinates concurrent changes across replicas and between blobs and metadata without distributed two-phase commit. Local transactions stay atomic on one node; the single-key metadata publish is the commit point; immutable content-addressed blobs make partial writes harmless; quorum, read repair, hint replay, and last-write-wins converge replicas without prepare locks or a coordinator."
artifacts: [{type: spec, path: openspec/changes/r6-metadata-ha-v2}]
related: ["001-origin-and-genesis", "017-scatter-gather-lease-quorum", "065-metadata-writes-that-need-a-majority", "092-an-older-write-should-not-win"]
difficulty: "advanced"
pattern: "commit-point-without-two-phase-commit"
teaches:
  - "Why a single commit point beats distributed prepare locks"
  - "How local transactions plus quorum writes stay available during partitions"
  - "Where two-phase commit would still be reconsidered"
---

A reviewer looked at an upload that touches several replicas and two metadata copies and asked the obvious question: "Why not wrap that in two-phase commit?" It is a fair question. Two-phase commit (2PC) is the textbook answer to atomic cross-node work, and momo clearly has work that spans nodes. The interesting answer is not "we forgot"; it is that the work was shaped so that no distributed transaction is needed.

This post explains that shape. It is also a record of the alternatives we rejected, so that a future change does not reach for a coordinator without knowing what it costs.

## The Real Problem

A single logical operation in a distributed object store can touch more than one machine. Uploading an object stores the blob on several data replicas and writes a small metadata record to several metadata replicas. Deleting an object writes a tombstone and updates reference counts. Overwriting an object may update a quota and a newest-version pointer. A cluster-wide replication mode switch changes behavior on every node.

Each individual step is easy to make atomic on one machine: an embedded key-value store gives a transaction that either lands whole or does not land at all. The hard part is the gap between machines. If steps on two replicas both run but one returns an error, or a node dies between them, the cluster is left half-changed. The textbook fix is to make every replica promise first, then commit together.

The trouble is that "promise first, commit together" introduces a new component that must be alive for any write to finish: a transaction coordinator. Momo is built around the opposite promise: any node can serve any request, there is no master or coordinator, and no external database cluster to elect one. A design that quietly requires a coordinator would undo the property that made the system simple to run.

## Why the Obvious Solutions Failed

We considered the obvious consistency mechanisms before shaping the write path around a commit point.

**Classic two-phase commit.** A coordinator asks every participant to prepare, holds locks on prepared rows, and then sends commit or abort. If the coordinator dies after some participants prepared, those participants stay blocked until it returns or an operator intervenes. A timeout cannot safely abort alone because another participant may already have committed. Making the coordinator reliable enough means running a quorum of coordinators with a consensus protocol, which in turn is a separate highly available database we deliberately do not want to operate. Even on a healthy day, 2PC adds a round trip and holds locks across the network for the length of the slowest replica.

**A distributed lock manager.** Locks move the problem to whoever grants them. The lock service becomes another coordinator, another failure domain, and another thing to tune. Contention on hot names turns fast writes into queues.

**Waiting for every replica before acknowledging.** This removes the coordinator but trades availability for it. One slow disk or a partitioned replica would stall every write, even though the system is designed to tolerate a missing or slow node by using a majority.

**A single global metadata transaction log.** A serial log is simple to reason about, but it puts every metadata write through one ordered stream. That is a throughput ceiling and a hot spot, and it pulls the system back toward a single authority.

What all four have in common is that they try to make the *cross-node* step atomic. Momo instead makes the cross-node step *idempotent and eventually convergent*, and keeps atomicity where it is cheap.

## The Solution

Momo splits an operation into one commit point and any number of harmless pre-commit steps. Four rules make that work.

### 1. Keep multi-key atomicity inside one node

An embedded key-value store gives a real transaction on a single machine: changing a quota counter, writing the object record, and updating a name pointer can happen in one write transaction. A crash either leaves all of those changes or none of them. No network protocol is involved, so there is nothing to coordinate and nothing to block.

This is why the transaction boundary is a single node's storage engine. If an invariant involves several keys on the same node, it belongs in one local transaction rather than in a distributed one.

### 2. Publish immutable blobs first, metadata last

Object data is content-addressed and immutable. Before any metadata is published, the blob is written to its data replicas. If a blob write succeeds on two replicas and then a third fails, the cluster has not changed any name or version. There is simply an unreferenced blob, and background garbage collection removes it later.

The metadata publish is the commit point. Until it succeeds, the operation is invisible to readers. After it succeeds, the blob is already durable. Crash between the two leaves an orphan rather than a dangling pointer.

### 3. Committing a metadata key uses a quorum, not prepare locks

A metadata record is small and identified by one key. Its replica set is computed from a consistent hash ring. A write applies the record locally and sends it concurrently to the other replicas:

```go
// Apply locally, fan out concurrently, and count acknowledgements.
// No replica holds a prepare lock waiting for a coordinator:
// a replica that is down simply does not get the record yet.
acks := 0
if isLocalReplica {
    if applyLocally(args) == nil {
        acks++
    }
}
remoteAcks, _ := replicateAll(replicas, args)
acks += remoteAcks

// Success means a majority acknowledged. A partial write is not an error
// state to roll back; it is a replica that will be repaired later.
if acks < majority(len(replicas)) {
    return quorumFailure()
}
```

A replica that misses the write does not block the cluster. It is repaired on the next read (read repair) or receives the record when it comes back (hint replay). Each replica applies the record idempotently, so replaying a write is safe. Concurrent writes to the same key are ordered by an authoritative timestamp with last-write-wins; version vectors track causality and make divergent writes visible rather than silently merging them.

Quorum means two things: a write is durably acknowledged, and two concurrent quorums cannot be disjoint. That prevents split-brain without anyone holding a lock.

### 4. Coordinate only the decisions that truly need one authority

Some decisions are not per-key writes: choosing which node runs a negotiation, or switching replication mode cluster-wide. Those use a lease with an expiry and an election, not a multi-node transaction. A lease is a single decision with a deadline; a failed holder is replaced after expiry. Nodes observe the winning value and converge. No participant sits blocked holding locks on a prepared write.

The result is a system where operations are either atomic on one node, or a sequence whose middle steps are harmless and whose final step is a single-key quorum publish. That is what replaces 2PC here.

## The Principle

> **Commit Point Over Coordinated Locks**
> When a distributed change can be split into reversible or harmless preparation and one idempotent single-key commit, do that instead of locking participants. Keep multi-key invariants inside one node's transaction. Use a quorum for durability and split-brain avoidance, and repair partial replicas in the background. Add a lease only for decisions that genuinely need a single authority.
>
> **Applies when**: the data written before commit is immutable or content-addressed, the commit is a single key, partial replicas can converge, and availability during partitions matters.
> **Doesn't apply**: a client requires atomic visibility of several keys across different shards, strict serializability, or a uniqueness constraint spanning shards.

## How We Verified

The behavior is exercised by deterministic tests rather than a large cluster:

- A metadata write with fewer than a majority of acknowledgements fails with an I/O error instead of returning success and diverging.
- A write that reaches a majority succeeds even when one replica is down; the missed replica is repaired (read repair) or receives the record when it returns (hint replay).
- Deleting a record replicates a tombstone; a node that missed the delete converges instead of resurrecting the name.
- A crash between blob write and metadata publish leaves an orphan blob that garbage collection sweeps; a crash after metadata publish leaves a durable, readable object.
- Concurrent writes resolve through the authoritative timestamp; out-of-order arrival does not let an older write win.
- Mode changes and lease failover run without any prepared-transaction state left behind.

These are the same properties the metadata-HA design depends on, and they are what makes the single-commit-point argument testable instead of aspirational.

## What Could Go Wrong (Failure Modes)

Every simplification has a cost. These are the ones we accept.

- **Stale reads.** A read from one replica may observe an older value until read repair catches up. The window is bounded by repair activity, not by a lock timeout.
- **Conflicting concurrent writes.** Two writers can both succeed on different quorums only if quorums overlap — and they do. The overlap is resolved by last-write-wins; the loser's value is replaced and the event is logged rather than silently hidden.
- **Quorum loss.** If fewer than a majority of replicas are reachable, the operation fails. It does not pretend to commit and reconcile later.
- **Orphan blobs.** A failed upload can leave an unreferenced blob. It costs disk until garbage collection runs; it never leaks a broken reference to a client.
- **Convergence delay.** Hint replay and repair are asynchronous. Recovery is eventual by design, so a node returning from a partition needs time to catch up.
- **Lease expiry edge.** A paused lease holder can keep acting after its lease expired until it notices. Fencing checks on the authoritative value limit the damage; the lease does not provide perfect linearizability.

We do not hide these behind a promise of strong consistency. They are the terms of the trade.

## When NOT to Use This (Boundaries)

Do not model an operation as a commit point if what the client needs is atomic visibility of several keys across shards. Concrete cases that would force a reconsideration:

- **Cross-shard rename or copy-and-delete** where readers may see neither name or both names but never a half-state.
- **Batch transactions** across objects in different shards that must all-or-nothing.
- **A uniqueness constraint** ("create only if this name does not exist anywhere") that must be enforced at the cluster level.
- **Cross-tenant ledger transfers** where debits and credits cannot be reconciled asynchronously.
- **Erasure-coded writes** if a stripe and its metadata must become visible in one indivisible step.

Even then, the first move is to change the data layout so the keys share one shard or one local transaction. If a cross-shard requirement remains, a per-key lease or an intent record with deterministic recovery is a better fit than a global blocking coordinator; the availability cost of classic 2PC is only worth paying when the requirement truly demands it.

## References / Dig deeper

- Sibling posts: [Origin and Genesis](/blog/posts/001-origin-and-genesis/), [Scatter-Gather, Lease, Quorum](/blog/posts/017-scatter-gather-lease-quorum/), [Metadata Writes That Need a Majority](/blog/posts/065-metadata-writes-that-need-a-majority/), [An Older Write Should Not Win](/blog/posts/092-an-older-write-should-not-win/)
- Design decisions: `docs/CORE/DESIGN_DECISIONS.md` (DD-4 quorum writes, any-replica reads; DD-5 async cross-region replication), `docs/CORE/DESIGN_PRINCIPLES.md`
- Metadata HA specification: `openspec/changes/r6-metadata-ha-v2/`, ADR `docs/adr/0073-r6-metadata-ha-v2.md`
- Quorum write implementation and tests: `src/p2p/metadata_rpc.go`, `src/p2p/metadata_quorum_test.go`
- Local storage transactions: `src/storage/storage.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1489
