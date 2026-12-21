# 0125-erasure-coding-v1

## Status
Proposed

## Confidence
Low

## Context
Mode 4 needs k+m shard math and reconstruction before mode-4 storage wiring.

## Decision
- Encode and reconstruct: `EncodeErasure(data,k,m)` SHALL return k systematic data + m parity equal-length shards bounded k+m<=32 (`EINVAL`); `ReconstructErasure` SHALL recover data from any k shards and refuse below k (`EIO`).

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1427
- PR: 
- Spec: `openspec/changes/erasure-coding-v1/`
- Blog: 

