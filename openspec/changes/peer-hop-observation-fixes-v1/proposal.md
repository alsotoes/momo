---
github_issue_id: 1483
github_issue_url: https://github.com/alsotoes/momo/issues/1483
github_issue_title: "bug(replication_order): guard contextualMode and data-path observation on peer hops (#1480 follow-up)"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [bug, go, severity:high, data-corruption, correctness, triage]
github_pr_id:
---
# Change: Peer-Hop Contextual Mode and Observation Guards

**PR:** https://github.com/alsotoes/momo/pull/1484

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1483 (business brief)
- https://github.com/alsotoes/momo/issues/1480 (predecessor runtime fixes)
- https://github.com/alsotoes/momo/issues/1475 (SWIM stigmergy, decay, size buckets)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)

## Why

Multi-node audit found that server-side contextual mode and data-path
observation ran on peer-forwarded hops too. A secondary Chain peer could flip
to Splay and silently drop the third replica, peer hops inflated observation
samples/latencies, and PrimarySplay feedback ignored `NodeLocalObservation` so
feedback sent to a non-controller node was dropped.

## What Changes

- Gate `contextualMode` in `ingest()` so only primary uploads (`!comm.IsPeer()`)
  apply size-bucket routing; peer forwards obey the negotiated mode.
- Skip `observeDataPath` for peer hops (`comm.IsPeer()`) in `job.finalize`.
- Align `RecordUploadFeedback` with `observeDataPath`: allow local recording on
  non-controllers when `node_local_observation=true` (then gossiped to the
  controller), while keeping defaults unchanged.
