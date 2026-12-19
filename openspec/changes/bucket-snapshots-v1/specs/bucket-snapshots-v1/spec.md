# Per-Bucket Metadata Snapshots

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1441

Provide immutable per-bucket metadata snapshots and restore without copying
immutable CAS blobs.

## ADDED Requirements

### Requirement: Snapshot create/list

`CreateBucketSnapshot(bucket)` SHALL capture metadata for objects under
`bucket/` bounded to 10000 (`EFBIG`), reject empty/slash bucket (`EINVAL`);
`ListBucketSnapshots` SHALL return snapshot headers filtered by bucket.

#### Scenario: Capture two objects

**Given** b/one and b/two plus other/x
**When** CreateBucketSnapshot("b") runs
**Then** snapshot has 2 objects and bucket b

### Requirement: Restore and delete

`RestoreBucketSnapshot(id)` SHALL remove newer bucket-prefixed names, restore
snapshot names/hash/size/path/modtime and clear tombstones, return restored
count, and fail `ENOENT` for missing id; `DeleteBucketSnapshot` removes snapshot
metadata.

#### Scenario: Restore reverts namespace

**Given** snapshot with b/one and b/two then b/three added and b/one deleted
**When** RestoreBucketSnapshot runs
**Then** b/ namespace has exactly snapshot entries and restored=2
