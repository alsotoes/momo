# 0144-peer-hop-observation-fixes-v1

## Status
Accepted

## Confidence
High

## Context
Multi-node audit found that server-side contextual mode and data-path
observation ran on peer-forwarded hops too. A secondary Chain peer could flip
to Splay and silently drop the third replica, peer hops inflated observation
samples/latencies, and PrimarySplay feedback ignored `NodeLocalObservation` so
feedback sent to a non-controller node was dropped.

## Decision
- Peer Forwards Keep Negotiated Mode: Peer-forwarded uploads (`comm.IsPeer() == true`) SHALL NOT be re-routed by `contextualMode`; only primary client uploads apply `OrderForSize(size)`.
- Peer Hops Do Not Record Data-Path Observations: `observeDataPath` SHALL NOT run for peer-forwarded hops. Primary uploads SHALL continue recording under the existing `observation_source` and sampling policy.
- Non-Controller Local Feedback Records Locally: `RecordUploadFeedback` SHALL record locally on a non-controller when `node_local_observation=true`, and SHALL drop feedback otherwise unless the node is the controller.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/096-peer-hops-are-not-primary-uploads.md

## References
- Issue: #1483
- PR: #1484
- Spec: `openspec/changes/peer-hop-observation-fixes-v1/`
- Blog: docs/blog/posts/096-peer-hops-are-not-primary-uploads.md

