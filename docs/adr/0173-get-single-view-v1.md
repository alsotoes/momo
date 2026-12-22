# 0173-get-single-view-v1

## Status
Proposed

## Confidence
Low

## Context
Each successful `CASStore.Get` paid three bbolt Views (namespace lookup,
quarantine check inside `openVerifiedBlob`, and metadata/path/modtime).

## Decision
- Single View read metadata and quarantine: `CASStore.Get` SHALL read namespace hash, object metadata/path/modtime and quarantine flag in one View, release the lock panic-safely, and open the blob outside any transaction. Inline/striped paths SHALL reuse the resolved metadata.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1560
- PR: 
- Spec: `openspec/changes/get-single-view-v1/`
- Blog: 

