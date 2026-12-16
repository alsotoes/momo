---
title: "Peer Hops Are Not Primary Uploads"
date: "2026-12-16T05:24:27Z"
draft: false
post_type: architecture
tags:
  - replication
  - correctness
  - adaptive
  - observation
categories:
  - p2p
summary: "Contextual size routing and data-path observation must run once per upload, at the primary. Gating both on peer connections prevents secondary Chain hops from flipping to Splay and losing a replica, stops inflated observation samples, and makes non-controller feedback honor node-local observation."
artifacts: [{type: spec, path: openspec/changes/peer-hop-observation-fixes-v1}, {type: adr, path: docs/adr/0144-peer-hop-observation-fixes-v1.md}, {type: issue, id: "1483"}]
related: ["095-when-the-order-changes-change-the-mode"]
difficulty: "advanced"
pattern: "act-once-at-the-edge"
teaches:
  - "Why peer forwards must obey the primary's negotiated mode"
  - "Why observation belongs to the primary upload, not internal hops"
  - "How NodeLocalObservation and gossip aggregation complete the feedback path"
---

The size-bucket and observation fixes in #1480 worked on a single-node test
cluster. On three nodes, internal peer hops repeated decisions that belong to
the primary upload, and one feedback guard still assumed a fixed controller.

## The Real Problem

Three defects appeared only with peer traffic or controller election:

1. `ingest()` applied `contextualMode` to **every** incoming connection. When
   Node 0 forwarded a Chain upload to Node 1 and Node 1's bucket order preferred
   Splay, Node 1 flipped to Splay. Because Node 1 was not the Splay primary, it
   stored locally and stopped — dropping Node 2's replica silently.
2. `finalize()` recorded a data-path observation for **every** hop. Under
   `node_local_observation=true`, secondary hops added 1-hop and 2-hop samples
   with artificially fast latencies, skewing gossip digests.
3. `RecordUploadFeedback` dropped feedback unless the receiving node was the
   controller. The client sends feedback to its initial daemon; with
   `node_local_observation=true` and the controller elected elsewhere, valid
   PrimarySplay feedback disappeared instead of being gossiped.

## Why obvious solutions failed

The first idea was to trust the primary to send the right mode and ignore the
secondary's buckets. That is exactly what the fix does, but it had to be
explicit: `ingestMode(comm, mode, size)` returns the negotiated mode for peer
connections and only calls `contextualMode` for primary client uploads.

The second idea was to deduplicate observations by hash. That still records a
sample for each hop and relies on timing to pick one. The simpler rule: a peer
hop is not a primary upload, so skip it. `finalize()` checks
`comm == nil || !comm.IsPeer()`; nil preserves unit-test jobs that model a
primary without a transport.

The third idea was to forward feedback from non-controller nodes over P2P. The
node already has the SWIM digest. Aligning `RecordUploadFeedback` with
`observeDataPath` lets a non-controller with `node_local_observation=true`
record locally; gossip aggregation then carries the digest to the controller.

## Shape of the fix

```go
func (rt *daemonRuntime) ingestMode(comm transport.Communicator, mode int, size int64) int {
	if comm == nil || comm.IsPeer() {
		return mode
	}
	return rt.contextualMode(mode, size)
}
```

`RecordUploadFeedback` now uses the same scope rule as `observeDataPath`:

```go
if !rt.cfg.ReplicationOrder.NodeLocalObservation && !metrics.IsControllerNode(rt.serverId) {
	return nil
}
```

> **Pattern: Act Once at the Edge**
> Apply request-level policy decisions only on the primary client connection;
> internal fan-out hops obey the decision already made. Same for observations:
> one upload, one sample.
> **Applies when**: a server both accepts client uploads and forwards to peers in
> the same code path.
> **Doesn't apply**: peer-to-peer health traffic that is itself what should be
> measured, or a role where each hop intentionally contributes independent
> evidence.

## Verification

- Peer-forwarded `Chain` ignores a size-bucket Splay preference; non-peer upload
  still routes by size.
- Peer-hop `finalize()` records zero observations under
  `node_local_observation=true`; primary finalizes record one.
- Non-controller `RecordUploadFeedback` records locally with
  `node_local_observation=true` and drops with `false`.
- Existing default (`enabled=false`) and `warn`/`auto` tests remain green;
  full suite, race, vet, gofmt, lint pass.

## Failure modes and boundaries

- `IsPeer()` must be set by every transport; it already gates CVE-007 auth and
  timestamp checks. A misclassified peer would be treated as a primary.
- With `node_local_observation=false` a non-controller still drops feedback by
  design; deployments that elect controllers should enable node-local
  observation and gossip aggregation.
- Peer-forwarded modes are no longer eligible for size buckets; only the
  primary's bucket order applies to a given upload.

## When NOT to use this pattern

Do not skip observation on peer hops when the metric you want is hop-level
network health; that needs its own explicit metric, not upload samples.

## References / Dig deeper

- Spec: `openspec/changes/peer-hop-observation-fixes-v1/`
- ADR: `docs/adr/0144-peer-hop-observation-fixes-v1.md`
- Issue: [#1483](https://github.com/alsotoes/momo/issues/1483)
- Related: [#1480](https://github.com/alsotoes/momo/issues/1480),
  [#1475](https://github.com/alsotoes/momo/issues/1475)
- Standards: [docs/CORE/STANDARDS.md](../../CORE/STANDARDS.md)
