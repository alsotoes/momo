# Reclaim Deleted Space on the Raw Block Backend

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1460

Prevent deleted blobs from permanently consuming raw device capacity while preserving crash-safe allocation state.

## ADDED Requirements

### Requirement: Reusable Space After Delete

Deleting a blob SHALL make its extent eligible for reuse or reclamation without affecting live blobs.

#### Scenario: Delete then reuse
**Given** a raw backend containing multiple blobs
**When** one blob is deleted and another is written
**Then** reclaimed/reusable space bounds device growth and live blobs remain readable

### Requirement: Crash-Safe Allocation Recovery

Allocation/compaction state SHALL survive crash and restart without losing or double-allocating live extents.

#### Scenario: Restart after delete
**Given** a blob is deleted and the process restarts
**When** the raw backend reopens
**Then** the allocation table is consistent and the live blob's hash reads correctly

#### Scenario: Crash during compaction
**Given** compaction is interrupted by crash
**When** the backend reopens
**Then** no live blob is lost and incomplete compaction state is recovered or discarded safely

### Requirement: Bounded Maintenance and Errors

Reclamation SHALL be bounded, observable, and map failures to POSIX errors including ENOSPC.

#### Scenario: Device full
**Given** no reclaimable or free space remains
**When** a write is attempted
**Then** it fails with ENOSPC and leaves existing allocation state unchanged

### Requirement: Device Limits and Guardrails

Writes SHALL enforce configured maximum object size and overflow-safe int64 offsets.

#### Scenario: Oversized object
**Given** an object larger than the resolved max object size
**When** it is written
**Then** the write is refused without advancing the allocator
