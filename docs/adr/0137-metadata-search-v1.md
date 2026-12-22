# 0137-metadata-search-v1

## Status
Accepted

## Confidence
High

## Context
Clients could only list every metadata entry; filtered name/size/time/hash
queries needed a bounded API.

## Decision
- Filtered search: `SearchMetadata` SHALL filter by prefix/suffix/hash/size/time, default limit 100 capped 1000, skip tombstones, return sorted FileMetadata, and reject invalid ranges with `EINVAL`.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1465
- PR: #1525
- Spec: `openspec/changes/metadata-search-v1/`
- Blog: 

