---
title: "Capacity Is Not a Constant"
date: "2026-12-11T05:04:01Z"
draft: false
post_type: architecture
tags:
  - bolt
  - sentinel
  - crush
  - placement
  - rebalance
categories:
  - storage
summary: "The placement algorithm understood weights all along. Every node just happened to be weight one. A cluster with mixed disks was therefore balanced by luck, and a node scheduled for decommission had nowhere to move its data. The missing piece was not math; it was a number in the config."
artifacts:
  - {type: spec, path: openspec/changes/capacity-aware-placement}
  - {type: adr, path: docs/adr/0099-capacity-aware-placement.md}
  - {type: issue, id: "1409"}
related: ["080-the-knobs-you-cannot-turn", "082-timeouts-are-not-universal"]
difficulty: "advanced"
pattern: "weighted-placement-and-drain"
teaches:
  - "Why weighted rendezvous hashing needs real weights"
  - "How to drain a node without losing a replica"
  - "Why a dry-run comes before a weight change"
---

Weighted rendezvous hashing was in the code from the start. For a node with
weight `w` and hash score `s`, the placement score is `-w / log(s)`: heavier
nodes win more often, and the distribution is mathematically proportional. The
algorithm was right.

Every node was constructed with `Weight: 1`.

So a cluster of one large NVMe host and two small VMs split data evenly, the
large host filled last, and the small hosts became the bottleneck. On
decommission, a node had no way to shed what it owned: placement is
deterministic, so simply turning a node off left replicas on a machine that was
leaving.

## One construction site

The first fix is not the formula; it is removing the three places that built a
cluster map by hand. The data listener, version replication, and the rebuild
source each did:

```go
nodes[i] = &common.Node{ID: i, Weight: 1, Addr: d.Host, Domain: d.FailureDomain}
```

They now call `common.NewClusterMap(daemons)`. If weights ever disagree between
the read path and the heal path, placement becomes non-deterministic and
replication quietly fights itself. One constructor removes that class of bug.

## Drain is a placement decision

With `drain = true`, CRUSH filters the node out of new placements. Existing blobs
become "misplaced": they sit on a node the placement no longer names. A bounded
pass walks the local store, and for each blob whose placement excludes this
node, it pushes to a placement holder and only then drops the local copy.

Order matters. The 🛡 Sentinel rule is push-before-drop: a failed push leaves
the blob in place, so the pass is idempotent and can never reduce the replica
count. A blob this node still owns is skipped entirely.

```go
for _, n := range placement {
    if n.ID == r.self {
        return false // still owned: nothing to do
    }
}
```

## Dry-run before the weight change

Changing a weight is a bulk data movement. `dry_run = true` logs the intended
migration per blob and changes nothing:

```text
DRY-RUN: would migrate 9f2c… to node 1
```

Operators can size the move, watch the count against `placement_scan_cap`, and
then apply. The pass is deliberately bounded: `max_shed_per_cycle` limits
moves per tick and `placement_scan_cap` limits examination, so a weight change
cannot saturate the network or the rebalance lock.

## Verification

- A ClusterMap test proves weights and domains survive construction.
- A distribution test places 2,000 hashes on a 9:1 cluster and asserts the
  heavy node takes the clear majority — the ⚡ Bolt check that the math is
  actually reached.
- Pass tests cover: unowned blob moves, owned blob stays, dry-run reports
  without moving, and a failing push keeps the local copy.

## Failure modes

- **Weight change without dry-run**: a large skew can move a lot of bytes at
  once. Bound it with `max_shed_per_cycle`, or run dry first.
- **Draining every node**: placement rejects a cluster with no positive
  weight, which is the correct loud failure.
- **Probe-less environments**: the pass does not depend on presence probes; the
  push response is the durability signal.

## References / Dig deeper

- Spec: `openspec/changes/capacity-aware-placement/`
- ADR: `docs/adr/0099-capacity-aware-placement.md`
- Issue: [#1409](https://github.com/alsotoes/momo/issues/1409)
- Umbrella: [#1403](https://github.com/alsotoes/momo/issues/1403)
- Code: `src/common/crush.go`, `src/server/rebalance.go`
- Standards: `docs/CORE/STANDARDS.md`
