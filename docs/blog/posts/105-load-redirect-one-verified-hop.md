---
title: "Load-Aware Read Redirects With One Verified Hop"
date: "2026-12-15T05:09:52Z"
draft: false
post_type: architecture
tags:
  - r11
  - p2p
  - load-balancing
  - adaptive
  - observability
categories:
  - p2p
summary: "Gossip already published peer load, but reads never consumed it. An opt-in bounded policy redirects reads on a saturated node (or a node far above its neighbour median) to a healthy alive placement replica, streams verified bytes over existing P2P Fetch, falls back locally on failure, and reports counters."
artifacts: [{type: spec, path: openspec/changes/load-redirect-v1}, {type: adr, path: docs/adr/0154-load-redirect-v1.md}, {type: issue, id: "1451"}]
related: ["062-stigmergic-disk-shedding", "104-cold-data-from-access-heat", "106-cooperative-cache-hint-not-replica"]
difficulty: "intermediate"
pattern: "one-hop-load-redirect"
teaches:
  - "Why a healthy target guarantees at most one redirect hop"
  - "How saturation and peer-median cohesion drive a bounded decision"
  - "Why read fallback to local keeps redirection safe"
---

Momo's gossip layer already publishes a small peer load summary. R11 used it
to rank shed targets, but read requests never consulted it: a node saturated
with in-flight requests kept serving reads locally while a replica in the
same placement had spare capacity. Adaptive systems call the missing loop
swarm cohesion: nodes aligning load decisions with their neighbours.

## The Real Problem

Reads enter through native and S3 surfaces and land in the storage core. The
clients have no redirect protocol: an S3 client cannot interpret a custom
"try peer N" reply, and changing the wire framing would break mixed-version
clusters. Yet a node just over its in-flight or disk threshold would benefit
from serving a few reads elsewhere.

The useful seam is lower down: after the store resolves an object to a blob
hash, it already knows how to fetch a blob from another replica through the
existing authenticated P2P path. For a read-only operation, streaming from a
healthy replica is transparent to every protocol.

That still needs guardrails:

1. **No loops.** Redirecting from a saturated node to another saturated node
   just moves the problem.
2. **No unsafe targets.** Only alive configured peers in the blob's placement
   with a fresh healthy report should be candidates.
3. **No oscillation or hammering.** A per-peer cooldown bounds repeated
   choices, and a node's own load is not compared against stale reports.
4. **No regression on failure.** If the peer fetch fails, the read must fall
   back to the local copy, not return an error.

## Why the Obvious Solutions Failed

**Protocol-level redirect responses.** Native and S3 clients cannot follow
them; changing the protocol breaks compatibility.

**Redirect whenever a peer is less loaded.** A healthy node would bounce
requests across the cluster and could ping-pong between two nodes. The decision
must require the *local* node to be under pressure (or far above its peer
median), not just the existence of a lighter peer.

**Unbounded per-hash redirect memory.** Keeping a cooldown map per blob hash
grows with the population. A fixed slice indexed by daemon id bounds memory
to the configured cluster size.

**Persist or write-route.** Writes have placement and durability semantics;
redirecting them would change the durability contract. Reads are safe because
the bytes are immutable and content-addressed, and verify-on-read still catches
corruption.

## The Solution

### 1. Optional storage seam with one verified hop

The storage core exposes an optional `readRedirectSource` seam implemented by
the existing `DaemonRebuildSource`. Before opening the local blob,
`CASStore.openVerifiedBlob` asks the policy for a target. If one is chosen it
streams the blob through the existing `Fetch` path, wraps it in the normal
verify-on-read reader when enabled, and reports success. Any fetch error
reports a fallback and continues into the unchanged local/degraded path.

Each open attempts at most one redirect. The chosen peer itself only redirects
when *its own* load says saturated or skewed; a healthy target does not, so
the maximum chain is one hop.

### 2. Saturation, freshness, placement, cooldown

The policy reads local load from the same sampler published to gossip, and
candidate reports from the latest `PeerLoad` per placement peer. A peer is a
candidate only when:

- it is alive in SWIM and in the blob's CRUSH placement;
- its load report is fresh (≤60 seconds old);
- it is below the saturation thresholds and strictly less loaded than local;
- it is not in its per-peer cooldown after a recent selection.

Local redirects happen when local disk/in-flight reaches the configured
thresholds. With cohesion enabled, a healthy local node also redirects when at
least `cohesion_min_peers` fresh peer reports exist and local in-flight is
`cohesion_ratio` × the peer median or higher. The multiplier and minimum peer
count are validated at configuration load; `0` disables cohesion.

### 3. Default off, bounded config

`[load_redirect]` is optional and disabled by default:

| Key | Default | Bound |
|---|---|---|
| `enabled` | `false` | boolean |
| `local_disk_saturated` | `95` | (0, 100] |
| `local_inflight_saturated` | `1000` | > 0 |
| `cooldown_seconds` | `5` | ≥ 0 |
| `cohesion_ratio` | `2.0` | [0, 100], 0 disables |
| `cohesion_min_peers` | `2` | ≥ 1 |

Invalid values fail configuration load with `EINVAL` naming the key. When
disabled, `openVerifiedBlob` performs one nil interface check and the existing
read path runs unchanged.

### 4. Telemetry and audit

Every policy decision updates counters exposed as `momo_load_redirect_*`
(attempts, successes, fallbacks, rejections, cohesion) and an optional
`/health/detailed` `load_redirect` block with config and counters. Redirect
selection and failed-fetch fallback emit audit log lines naming hash, local
node, target peer, and the load values that justified the decision.

## The Principle

> **Redirect Reads Only From a Pressured Node to a Healthy Placement Replica**
> Keep redirection at a storage seam that every protocol shares; require the
> local node to be saturated or skewed relative to fresh peer reports; require
> the target to be alive, healthy, fresh, in placement, and less loaded; enforce
> a bounded per-peer cooldown; attempt exactly one hop; verify streamed bytes;
> and fall back locally on any failure. Default it off and never use it for
> writes or durability decisions.
>
> **Applies when**: reads are content-addressed and replicas exist; protocol
> redirects would break clients; load reports are advisory and fresh.
> **Doesn't apply**: write traffic, placement decisions, or clusters without
> reliable liveness/load reports.

## How We Verified

- Config tests cover defaults, a full valid override, and every invalid bound
  with `EINVAL` naming the key.
- Policy tests cover disabled rejection, healthy local no-op, saturated local
  target selection among healthy/saturated peers, cooldown blocking, dead and
  stale peer rejection, cohesion trigger against peer median, single-node
  placement rejection, and attempt/success/fallback/rejection/cohesion counters.
- Storage tests cover a successful redirected read returning verified peer
  bytes and reporting success, a failed target falling back to local bytes and
  reporting failure, and no redirect target preserving local behavior.
- Metrics/health tests cover populated counters and zero/omitted values without
  a provider.
- Existing storage/degraded/rebuild tests run unchanged; build, vet, gofmt,
  linter, and race tests pass.

## What Could Go Wrong (Failure Modes)

- **Stale load reports.** Reports older than 60s are ignored; a peer reporting
  fresh but high load is skipped rather than guessed.
- **Redirect target goes down after selection.** Fetch fails, the read falls
  back locally, and a fallback counter/audit line records it.
- **Cooldown memory.** The cooldown slice is sized by daemon count, never blob
  count; it cannot grow with objects.
- **Cohesion noise on small clusters.** Requires `cohesion_min_peers` fresh
  reports and defaults to disabled; enable observation first if needed.
- **Read corruption.** The redirected stream uses the same verify-on-read
  wrapper as local reads when enabled; a mismatch quarantines the blob for
  self-heal and does not silently propagate bad bytes.

## When NOT to Use This

Do not enable redirection on a cluster where peer load is unreliable or where
reads must never touch the network (single-node or isolated nodes reject
naturally by placement). Do not treat it as a write scheduler or as a durability
mechanism; those remain with placement and R3 durability barriers.

## References / Dig deeper

- Specification: `openspec/changes/load-redirect-v1/`
- Architecture decision: `docs/adr/0154-load-redirect-v1.md`
- Sibling posts: [Shedding Load Without a Coordinator](/blog/posts/062-stigmergic-disk-shedding/), [Cold Data From Access Heat](/blog/posts/104-cold-data-from-access-heat/)
- Protocol and config: `docs/REFERENCE/P2P.md`, `docs/ARCHITECTURE.md` (§4c), `docs/GUIDES/CONFIGURATION.md` (`[load_redirect]`), `conf/momo.conf`
- Adaptive gaps: `docs/REFERENCE/ADAPTIVE_GAPS.md`
- Standards: [docs/CORE/STANDARDS.md](../CORE/STANDARDS.md)
- Code: `src/server/load_redirect.go`, `src/storage/rebuild.go`, `src/server/rebuild_source.go`, `src/p2p/gossip.go`, `src/common/config.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1451
