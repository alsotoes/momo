# 0173-get-single-view-v1

## Status
Accepted

## Confidence
High

## Context
Each successful `CASStore.Get` paid three bbolt Views (namespace lookup,
quarantine check inside `openVerifiedBlob`, and metadata/path/modtime).

## Decision
- Single View read metadata and quarantine: `CASStore.Get` SHALL read namespace hash, object metadata/path/modtime and quarantine flag in one View, release the lock panic-safely, and open the blob outside any transaction. Inline/striped paths SHALL reuse the resolved metadata.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1560
- PR: #1561
- Spec: `openspec/changes/get-single-view-v1/`
- Blog: 

