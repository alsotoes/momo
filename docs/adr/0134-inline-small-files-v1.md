# 0134-inline-small-files-v1

## Status
Proposed

## Confidence
Medium

## Context
Tiny objects paid backend blob-store latency. Data-on-MDT stores small payloads
inline in metadata without changing content hashes or APIs.

## Decision
- Opt-in inline threshold: `[storage] inline_max_size` SHALL default 0 (disabled), accept 0..65536 and reject invalid (`EINVAL`); factory SHALL disable inline with audit log when encryption or gzip compression is active.
- Inline round-trip and fallback: Eligible payloads (size<=threshold, exact read) SHALL store in `inline_blobs` in the metadata tx and Get SHALL return them without backend access; larger payloads SHALL use backend; inline data SHALL survive restart and be cleaned by GC orphan deletion.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Partial
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1462
- PR: #1528
- Spec: `openspec/changes/inline-small-files-v1/`
- Blog: 

