# 0137-metadata-search-v1

## Status
Proposed

## Confidence
Low

## Context
Listing today is prefix/pagination-based over local or scatter-gathered metadata; filtering by size, modification time, content type, tags, or user metadata requires scanning. Secondary indexes in BoltDB (materialized views, Scylla DB lesson) enable bounded metadata queries without full scans, forming the non-AI search foundation before any vector/semantic work.

## Decision
- Bounded Filter Matrix: Search SHALL support a documented set of filters (path prefix, bucket/tenant, size range, modified-time range, content type, tags, user metadata) with validated value bounds and cursor pagination.
- Transactional Index Maintenance: Secondary indexes SHALL be updated atomically with metadata writes/deletes/versions and SHALL support rebuild/repair after restore or corruption detection.
- Distributed and Tenant-Safe Execution: Distributed search SHALL query shard owners/peers with bounded fan-out/deadlines, enforce ACL/tenant filtering before returning results, and expose partial-failure behavior.
- Query Resource Bounds: Search SHALL bound result counts, filter sizes, index memory/disk growth, and per-request CPU/time.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1465
- PR: 
- Spec: `openspec/changes/metadata-search-v1/`
- Blog: 

