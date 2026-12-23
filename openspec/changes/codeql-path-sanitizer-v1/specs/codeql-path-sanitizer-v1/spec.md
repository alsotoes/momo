# LocalBlobStore Path Sanitizer Barrier

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1676

Give CodeQL a recognized sanitizer barrier on blob paths.

## ADDED Requirements

### Requirement: Blob paths pass filepath.IsLocal

`LocalBlobStore.blobPath` SHALL validate its relative path with
`filepath.IsLocal` and return `syscall.EINVAL` on failure before any filesystem
operation.

#### Scenario: Valid paths remain usable

**Given** a valid alphanumeric or dotted hash
**When** `PutBlob` and `GetBlob` run
**Then** the path resolves under `base/blobs` and round-trips normally.

#### Scenario: Invalid components still rejected

**Given** a hash producing `..` components
**When** any LocalBlobStore operation runs
**Then** it returns `syscall.EINVAL`.
