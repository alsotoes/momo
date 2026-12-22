# 0143-replication-order-runtime-fixes-v1

## Status
Accepted

## Confidence
High

## Context
Post-merge audit found five runtime defects: order changes never updated the
active mode, cumulative gossip merges inflated samples, decay touched active
modes and lacked re-exploration, PrimarySplay feedback reported success with
offline placement peers and dialed all daemons, and size buckets were not used
on the live write path.

## Decision
- Live Mode Switch on Reorder: `refreshOrder()` SHALL preserve the active mode identity when the order changes. With `promotion_policy=promote_top` (default) it SHALL switch to the promoted top mode when the durability floor allows; `follow_active` SHALL only realign `currentIndex` without switching.
- Delta-Only Gossip Aggregation: Peer digests SHALL be merged as per-peer deltas (`deltaSamples = current.Samples - previous.Samples`), not cumulative snapshots; unchanged or duplicate snapshots SHALL add zero; a sample counter reset SHALL merge the new snapshot as a reset.
- Idle-Only Decay and Optional Canary: Decay SHALL only affect modes whose `LastUpdated` is at least the decay interval old. An optional configurable canary (`canary_interval_seconds`, `canary_mode`) SHALL periodically probe a configured mode; both default off.
- Accurate PrimarySplay Feedback Target: PrimarySplay feedback SHALL use the placement replica count for `replicas` and `Success == (acked == replicas)`, so failed peer dials/handshakes report failure. Feedback SHALL dial only the initial target daemon, not every daemon.
- Live Size-Bucket Routing: When `size_buckets` is configured, server-coordinated uploads SHALL select `Chain`/`Splay` using `OrderForSize(meta.Size)`; without buckets or for client-driven modes the negotiated mode is unchanged.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/095-when-the-order-changes-change-the-mode.md

## References
- Issue: #1480
- PR: #1481
- Spec: `openspec/changes/replication-order-runtime-fixes-v1/`
- Blog: docs/blog/posts/095-when-the-order-changes-change-the-mode.md

