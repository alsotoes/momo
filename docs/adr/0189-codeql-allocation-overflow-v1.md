# 0189-codeql-allocation-overflow-v1

## Status
Accepted

## Confidence
High

## Context
CodeQL reports four `go/allocation-size-overflow` highs:
`needleCRC` allocates a frame from payload length, `RPC.Encode` allocates from
unbounded payload length, and `storeMetadataHint` allocates from unbounded
args length.

## Decision
- Payload allocations are bounded: `needleCRC`, `RPC.Encode` and `storeMetadataHint` SHALL never allocate based on unchecked payload length values.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1672
- PR: #1673
- Spec: `openspec/changes/codeql-allocation-overflow-v1/`
- Blog: 

