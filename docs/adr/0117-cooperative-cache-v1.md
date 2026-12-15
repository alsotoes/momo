# 0117-cooperative-cache-v1

## Status
Proposed

## Confidence
Low

## Context
Proxied blobs are cached in node memory, but peers cannot discover which node already holds a hot cached copy, and clients lose cache on restart. IPFS Bitswap cooperative caching and Lustre PCC suggest spreading hot reads and reusing disk cache safely. Cache copies must never masquerade as durable replicas or bypass auth/tenant checks.

## Decision
- Cooperative Cache Advertisement: When enabled, nodes SHALL advertise bounded cached-blob availability and capacity through existing P2P/gossip mechanisms and SHALL select cached peers only as read candidates after verifying content.
- Bounded Expiry and Eviction: Cache entries SHALL obey configured memory/disk bounds and expiry/eviction, and stale/corrupt cached bytes SHALL fall back to a durable source.
- Persistent Client Cache Safety: An optional client-side disk cache SHALL validate cached metadata version/ETag before serving, SHALL survive restart, and SHALL fall back to the server on mismatch/corruption.
- Tenant and Authorization Isolation: Cache lookup/storage SHALL respect tenant and ACL boundaries and SHALL never serve cached data across tenants or to unauthorized clients.
- Default-Preserving and Observable: Cache features SHALL be explicitly configured, bounded, and observable; disabled settings SHALL preserve current behavior.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1466
- PR: 
- Spec: `openspec/changes/cooperative-cache-v1/`
- Blog: 

