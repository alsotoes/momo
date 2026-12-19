# 0136-raw-backend-compaction-v1

## Status
Proposed

## Confidence
Low

## Context
RawBlobStore used a bump allocator that never reclaimed deleted extents, so
churn could exhaust the device. Deleted space must become reusable without
losing live blobs or breaking restart recovery.

## Decision
- Persisted free-extent reuse: `DeleteBlob` SHALL return deleted extents to the persisted free list and merge adjacent ranges; `PutBlob` SHALL reuse the first fitting extent before bumping the high-water offset. Free list and allocation table updates SHALL commit in one bbolt transaction.
- Crash-safe restart recovery: Free extents and allocations SHALL survive restart; data is written before the allocation commit so a crash cannot corrupt a live blob.
- Space telemetry and POSIX errors: `SpaceUsage` SHALL expose used/free/fragmented/capacity bytes; `CASStore` forwards it and `/metrics` emits `momo_raw_*` gauges when active. Oversized objects (`EFBIG`), overflow (`EIO`), dedup no-op, and ENOSPC (`ENOSPC`) SHALL remain explicit.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: docs/blog/posts/111-raw-backend-reuses-deleted-extents.md

## References
- Issue: #1460
- PR: 
- Spec: `openspec/changes/raw-backend-compaction-v1/`
- Blog: docs/blog/posts/111-raw-backend-reuses-deleted-extents.md

