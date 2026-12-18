---
title: "Let Every Node Teach the Order: Bounded Gossip Stigmergy"
date: "2026-12-16T05:24:23Z"
draft: false
post_type: architecture
tags:
  - replication
  - adaptive
  - p2p
  - metrics
categories:
  - p2p
summary: "Controller-only observation blinded adaptive replication order to traffic on other nodes. Bounded SWIM gossip digests, score decay, size buckets, and BoltDB persistence let every node contribute evidence and keep stale metrics from starving a mode."
artifacts: [{type: spec, path: openspec/changes/swim-stigmergy-replication-order-v1}, {type: adr, path: docs/adr/0142-swim-stigmergy-replication-order-v1.md}, {type: issue, id: "1475"}]
related: ["093-warn-before-you-rewire", "095-when-the-order-changes-change-the-mode", "098-size-buckets-cannot-route-primarysplay"]
difficulty: "advanced"
pattern: "stigmergic-aggregation"
teaches:
  - "Why bounded fixed-size digests beat shipping full trackers over gossip"
  - "How snapshot timestamps prevent double-counting peer evidence"
  - "Why confidence decay and size buckets are needed for non-stationary workloads"
---

The adaptive replication order was still a single-controller learner. Under
CRUSH placement, uploads land on any node, but only the controller observed its
own local uploads. The rest of the cluster was effectively silent, and a mode
that failed once during an incident could stay starved forever.

## The Real Problem

Three gaps remained after trusted PrimarySplay feedback and guardrails:

- **Visibility:** a non-controller node had local evidence but no way to
  contribute it. Shipping every tracker snapshot would be large and unbounded.
- **Starvation:** a greedy EWMA never forgets a stale failure. If a mode was not
  selected, no new samples arrived to correct its old score, so recovery could
  not bring it back.
- **Context:** small chunk writes and large object transfers have different
  latency and throughput regimes. One global ranking mixes both, and a workload
  shift can invalidate the learned order.

Learned state also vanished on restart, slowing convergence after every rollout.

## Why obvious solutions failed

The first idea was to broadcast the full per-mode tracker object. That grows
with cluster and metric history and turns gossip into a bulky state transfer.
We chose a fixed-size digest instead: at most eight entries of 37 bytes each,
carried only when non-empty in the existing `MsgLoad` payload. Old nodes and
small messages keep the historical 20-byte wire form. The digest is truncated
on encode and bounded on decode, rejecting oversized counts.

The second trap was to merge peer digests every tick. A digest is a snapshot,
not a delta. Merging the same snapshot repeatedly would inflate its weight and
drown local evidence. Each digest carries the peer's `UpdatedUnixNano`; the
controller remembers the last merged timestamp per peer and merges only newer
snapshots. The merge is sample-weighted, so a peer with 100 samples counts more
than a peer with 2.

The third idea was to keep only the latest scores. Scores are derived from EWMA
statistics, so decaying the score would be overwritten on the next observation.
Decay instead reduces sample confidence and moves success/error rates toward
the neutral 0.5, letting a recovered mode become reliable again after new
evidence.

## The solution: bounded stigmergy with explicit knobs

All new behaviour is opt-in and configurable:

```ini
[replication_order]
node_local_observation = false  # every node records local observations
gossip_aggregation = false      # bounded mode digest over SWIM gossip
score_decay_seconds = 0         # decay stale confidence (0 disables)
score_decay_factor = 0.1
persist_interval_seconds = 0    # BoltDB persistence (0 = memory only)
size_buckets =                  # e.g. 1024,1048576
```

The gossip load summary gained an optional fixed section: a one-byte count and
fixed 37-byte entries (mode, latency, throughput, success/error rates, samples).
`node_local_observation` lets non-controllers record local `Chain`/`Splay`
observations into their process tracker. When `gossip_aggregation` is active,
each node includes its `LocalDigest()` in the load sampler and the controller
reads peer snapshots from the gossip transport view.

Size buckets update both the global stats and a per-bucket stats map. The
tracker records the bucket matching `SizeBytes`, and `OrderForSize(size)` ranks
using that bucket's stats when thresholds are configured, falling back to the
global order otherwise. Persistence uses a small BoltDB store with the
`replication_mode_perf` bucket, saving a snapshot at `persist_interval_seconds`
and restoring it before the controller loop starts.

> **Pattern: Stigmergic Aggregation**
> Let peers leave bounded, timestamped summaries of local evidence and merge
> only newer snapshots; decay stale confidence so exploration never dies.
> **Applies when**: multiple nodes observe different parts of a workload and a
> central learner sees only a slice, with a bandwidth-limited gossip channel.
> **Doesn't apply**: tiny clusters where one controller sees all traffic, or
> signals that need exact causal ordering — a bounded EWMA digest is an
> aggregate, not a log.

## Verification

- Gossip payload tests cover fixed base compatibility, digest round-trip,
  truncation to eight entries, oversized count rejection, and length mismatch.
- Tracker tests cover decentralized merge weighting, decay toward neutral,
  bucket-specific ordering, and digest mirroring.
- Server tests cover non-controller node-local observation, digest sampler
  wrapping, and peer snapshot conversion.
- Metrics tests cover merge-once-per-snapshot, updated snapshots merging again,
  decay interval gating, and BoltDB persist interval gating.
- Config tests cover defaults, overrides, and all invalid values; persistence
  store tests cover save/load/reopen. Full suite, race, vet, gofmt, and lint
  pass.

## Failure modes and boundaries

- Digests are summaries; they do not preserve exact per-observation causality.
  Merge weights by sample count and clamps fully decayed rates.
- Gossip is best-effort. A missing peer digest just leaves that evidence
  unmerged; local observation still works.
- Decay can make a good mode temporarily unreliable again; that is the
  exploration cost. Operators choose the interval/factor and can disable it.
- `node_local_observation` and `gossip_aggregation` default off to preserve
  single-controller behaviour. Enabling them increases gossip payload size only
  when digests exist, bounded to roughly 317 bytes.

## When NOT to use this pattern

Do not use gossip aggregation for correctness decisions that require a quorum
or exact ordering. Do not enable decay in a system where workload is stationary
and a mode must never be re-explored; the static config order is simpler.

## References / Dig deeper

- Spec: `openspec/changes/swim-stigmergy-replication-order-v1/`
- ADR: `docs/adr/0142-swim-stigmergy-replication-order-v1.md`
- Issue: [#1475](https://github.com/alsotoes/momo/issues/1475)
- Related: [#1474](https://github.com/alsotoes/momo/issues/1474),
  [#1425](https://github.com/alsotoes/momo/issues/1425)
- Standards: [docs/CORE/STANDARDS.md](../../CORE/STANDARDS.md)
