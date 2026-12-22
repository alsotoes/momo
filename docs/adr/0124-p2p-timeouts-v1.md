# 0124-p2p-timeouts-v1

## Status
Accepted

## Confidence
High

## Context
The P2P transport used hardcoded 5 s write and 30 s read deadlines for every
gossip, metadata, lease and blob-presence RPC. WAN clusters can false-timeout
on writes; fast clusters may want quicker dead-peer detection. Separately, the
QUIC data dial still ignored `[server] dial_timeout` while TCP honoured it.

## Decision
- Configurable P2P Deadlines: The P2P TCP transport SHALL use `[p2p] write_timeout` and `[p2p] read_timeout` for its RPC deadlines.
- Defaults Preserve Behavior: Absent keys SHALL keep 5 s writes and 30 s reads.
- Invalid Values Are Refused: Non-positive or non-integer values SHALL fail at load.
- QUIC Uses the Configured Dial Timeout: The QUIC data dial SHALL use `[server] dial_timeout`.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/086-gossip-needs-its-own-timeouts.md

## References
- Issue: #1421
- PR: #1422
- Spec: `openspec/changes/p2p-timeouts-v1/`
- Blog: docs/blog/posts/086-gossip-needs-its-own-timeouts.md

