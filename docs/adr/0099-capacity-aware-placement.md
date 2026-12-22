# 0099-capacity-aware-placement

## Status
Accepted

## Confidence
High

## Context
CRUSH already implements weighted rendezvous hashing, but every ClusterMap was
built with `Weight: 1`, so heterogeneous disks and hosts could not be sized
honestly and a node had no drain path. Placement was correct but capacity-blind.

## Decision
- Weighted Placement: Each daemon's configured weight reaches CRUSH placement through one shared ClusterMap constructor.
- Drain Flag: A node with `drain = true` is excluded from new placements, and its existing blobs migrate to their placement holders.
- Safety: A placement pass never drops a blob before its push succeeds and never moves a blob this node still owns.
- Dry Run: `dry_run=true` reports intended migrations without pushing or dropping bytes.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/081-capacity-is-not-a-constant.md

## References
- Issue: #1409
- PR: #1410
- Spec: `openspec/changes/capacity-aware-placement/`
- Blog: docs/blog/posts/081-capacity-is-not-a-constant.md

