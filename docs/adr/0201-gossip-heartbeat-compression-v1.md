# 0201-gossip-heartbeat-compression-v1

## Status
Accepted

## Confidence
High

## Context
`docs/REFERENCE/P2P.md` listed heartbeat compression as future work: large
peer lists (bounded at 256 peers) cost WAN bytes on every heartbeat.

## Decision
- Capability trailer and compressed heartbeat: `HeartbeatPayload` SHALL carry an optional `MCP1` capability trailer that older decoders ignore. A sink node SHALL send `MsgHeartbeatGzip` to peers that advertised `GossipCapHeartbeatGzip` when the encoded payload is at least 256 bytes and compression makes it smaller; all other peers SHALL receive `MsgHeartbeat`.
- Bounded decompression: Decompression SHALL cap output at 1 MiB and reject malformed or oversized compressed payloads with EBADMSG, counting rejections.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/116-smaller-heartbeats-without-breaking-old-peers.md

## References
- Issue: #1618
- PR: #1685
- Spec: `openspec/changes/gossip-heartbeat-compression-v1/`
- Blog: docs/blog/posts/116-smaller-heartbeats-without-breaking-old-peers.md

