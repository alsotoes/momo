# 0155-bucket-snapshots-v1

## Status
Proposed

## Confidence
Low

## Context
Per-bucket point-in-time restore needed an immutable metadata snapshot without
duplicating immutable CAS blobs.

## Decision
- Snapshot create/list: `CreateBucketSnapshot(bucket)` SHALL capture metadata for objects under `bucket/` bounded to 10000 (`EFBIG`), reject empty/slash bucket (`EINVAL`); `ListBucketSnapshots` SHALL return snapshot headers filtered by bucket.
- Restore and delete: `RestoreBucketSnapshot(id)` SHALL remove newer bucket-prefixed names, restore snapshot names/hash/size/path/modtime and clear tombstones, return restored count, and fail `ENOENT` for missing id; `DeleteBucketSnapshot` removes snapshot metadata.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1441
- PR: 
- Spec: `openspec/changes/bucket-snapshots-v1/`
- Blog: 

