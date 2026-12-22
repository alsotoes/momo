# 0174-getmeta-single-view-v1

## Status
Accepted

## Confidence
High

## Context
`CASStore.GetMeta` opened two bbolt read transactions (`lookupHash` then
object metadata/path/modtime), adding overhead to the HEAD/query metadata path.

## Decision
- Single transaction metadata read: `CASStore.readMetaLocalTx` SHALL resolve tombstone, namespace hash, object metadata, path and modtime inside one bbolt `View` with one `[]byte(name)` conversion, returning the same errors as before.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1556
- PR: #1557
- Spec: `openspec/changes/getmeta-single-view-v1/`
- Blog: 

