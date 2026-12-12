# Stream FUSE Writes Instead of Buffering the Object

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1414

Make FUSE writes bounded-memory and large-object safe, then let FUSE follow the
storage object limit instead of a private cap.

## ADDED Requirements

### Requirement: Bounded Memory

A FUSE create/write SHALL NOT allocate memory proportional to the file size.

#### Scenario: Large write
**Given** a file larger than available heap headroom but within the object limit
**When** it is written through momofs
**Then** the write succeeds with peak memory independent of file size

### Requirement: Single Hash Pass

The content SHALL be hashed exactly once while streaming to the spool, and the
stored object SHALL be verified against that hash.

#### Scenario: Hash mismatch
**Given** content changed between spool and store
**When** the persisted digest is verified
**Then** the write fails and the spool is removed

### Requirement: Cleanup

The spool SHALL be removed on success, failure, cancellation, and after
recovery of a crashed process.

#### Scenario: Failed store
**Given** the final store returns ENOSPC
**When** the write fails
**Then** no spool file remains

#### Scenario: Stale spool after a crash
**Given** a spool file older than the recovery window in the configured spool directory
**When** the filesystem is constructed
**Then** the stale spool is removed and newer spools are kept

### Requirement: Follow the Storage Limit

After the streaming path is in place, FUSE SHALL use `[storage] max_object_size`
and MUST NOT keep a separate, smaller default cap.

#### Scenario: Raised object limit
**Given** `[storage] max_object_size` is raised and FUSE is enabled
**When** a file under that limit is written
**Then** it is accepted without a FUSE-specific ceiling

#### Scenario: Above the limit
**Given** a file above the object limit
**When** it is written
**Then** the write fails with EFBIG before storing bytes
