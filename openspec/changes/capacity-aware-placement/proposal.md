# Change: Capacity-Aware CRUSH Weights and Bounded Drain

**PR:** https://github.com/alsotoes/momo/pull/1410

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1409
- https://github.com/alsotoes/momo/issues/1403 (umbrella: adaptive systems maturity)

## Why

CRUSH already implements weighted rendezvous hashing, but every ClusterMap was
built with `Weight: 1`, so heterogeneous disks and hosts could not be sized
honestly and a node had no drain path. Placement was correct but capacity-blind.

## What Changes

- `[daemon.N] weight` (integer >= 1, default 1) and `[daemon.N] drain` (boolean), parsed and validated.
- `common.NewClusterMap` becomes the single construction site for the data
  listener, version replication, and rebuild, so every placement agrees.
- A bounded placement pass moves blobs this node no longer owns to a placement
  holder, push-before-drop.
- `[rebalance] placement_scan_cap` (default 64) bounds the pass; `dry_run`
  (default false) logs intended moves without touching bytes.

## Non-Goals

- Learned weights from free-space skew: operators set weights first.
- Heat-based placement (ADAPTIVE_SYSTEMS #7): needs access counters.
- Automated drain orchestration: `drain = true` is the manual primitive.
