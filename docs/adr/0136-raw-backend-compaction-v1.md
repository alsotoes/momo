# 0136-raw-backend-compaction-v1

## Status
Proposed

## Confidence
Low

## Context
`RawBlobStore` uses a bump allocator and never reclaims deleted blob space (`src/storage/raw_blobstore.go` notes a future compaction pass). Deleted/replaced objects fragment the device and can exhaust it despite free logical space; volume/adaptive backends already punch holes.

## Decision
- Reusable Space After Delete: Deleting a blob SHALL make its extent eligible for reuse or reclamation without affecting live blobs.
- Crash-Safe Allocation Recovery: Allocation/compaction state SHALL survive crash and restart without losing or double-allocating live extents.
- Bounded Maintenance and Errors: Reclamation SHALL be bounded, observable, and map failures to POSIX errors including ENOSPC.
- Device Limits and Guardrails: Writes SHALL enforce configured maximum object size and overflow-safe int64 offsets.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1460
- PR: 
- Spec: `openspec/changes/raw-backend-compaction-v1/`
- Blog: 

