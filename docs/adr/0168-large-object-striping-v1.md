# 0168-large-object-striping-v1

## Status
Proposed

## Confidence
Low

## Context
Large objects benefit from progressive striped layout while default behavior
must stay unchanged.

## Decision
- Opt-in stripe threshold: `[storage] large_object_stripe_size` SHALL default 0 (disabled), accept 0 or >=4096 (`EINVAL` otherwise); small/default objects SHALL keep single-blob path.
- Striped round-trip: Objects larger than threshold SHALL store striped blobs + metadata record and Get SHALL reassemble identical bytes including after restart.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1463
- PR: 
- Spec: `openspec/changes/large-object-striping-v1/`
- Blog: 

