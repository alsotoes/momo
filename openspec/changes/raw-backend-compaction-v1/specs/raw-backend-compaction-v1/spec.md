# Raw Backend Space Reclamation

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1460

Reclaim deleted raw backend extents via a persisted coalescing free list while
preserving live blobs, restart recovery, and POSIX error behavior.

## ADDED Requirements

### Requirement: Persisted free-extent reuse

`DeleteBlob` SHALL return deleted extents to the persisted free list and merge
adjacent ranges; `PutBlob` SHALL reuse the first fitting extent before bumping
the high-water offset. Free list and allocation table updates SHALL commit in
one bbolt transaction.

#### Scenario: Reuse keeps high-water bounded

**Given** two 10-byte blobs allocated, one deleted, and a new 10-byte blob put
**When** reuse runs
**Then** the new blob occupies the freed extent and capacity stays 20 bytes

#### Scenario: Adjacent deletes coalesce

**Given** two adjacent extents deleted
**When** the free list is inspected
**Then** free bytes equal their sum (20)

### Requirement: Crash-safe restart recovery

Free extents and allocations SHALL survive restart; data is written before the
allocation commit so a crash cannot corrupt a live blob.

#### Scenario: Restart preserves reusable space

**Given** a deleted extent and store close/reopen
**When** a new blob is put
**Then** it reuses the free extent and capacity does not grow

### Requirement: Space telemetry and POSIX errors

`SpaceUsage` SHALL expose used/free/fragmented/capacity bytes; `CASStore`
forwards it and `/metrics` emits `momo_raw_*` gauges when active. Oversized
objects (`EFBIG`), overflow (`EIO`), dedup no-op, and ENOSPC (`ENOSPC`) SHALL
remain explicit.

#### Scenario: Raw metrics exposed

**Given** an active raw backend provider
**When** metrics are scraped
**Then** used/free/fragmented/capacity gauges appear
