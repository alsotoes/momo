# Blob Hash Validation

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1668

Prevent path traversal through blob hash components.

## ADDED Requirements

### Requirement: Blob hashes cannot escape storage

`LocalBlobStore` SHALL reject any hash that is empty or contains characters
outside `A-Za-z0-9_-` before constructing or using a filesystem path.

#### Scenario: Traversal-like hashes rejected

**Given** a `LocalBlobStore`
**When** `PutBlob`, `GetBlob`, `DeleteBlob`, `SyncBlob`, `SyncDir`,
`BlobExists` or `BlobSize` receives a hash with dots, separators, NUL bytes or
an empty value
**Then** the operation returns `syscall.EINVAL` and touches no path outside
the blob root.

#### Scenario: Valid hashes keep working

**Given** a `LocalBlobStore`
**When** a normal alphanumeric hash is stored and read
**Then** the round-trip succeeds unchanged.
