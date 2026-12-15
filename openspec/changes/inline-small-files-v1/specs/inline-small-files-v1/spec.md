# Inline Small Files (Data-on-MDT)

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1462

Store small objects inline in CAS metadata to reduce backend overhead without weakening integrity, durability, security, or compatibility.

## ADDED Requirements

### Requirement: Opt-In Bounded Threshold

The storage config SHALL support `[storage] inline_max_size` in bytes, default `0` (disabled), and SHALL reject negative, non-integer, or over-ceiling values at load.

#### Scenario: Default disabled
**Given** no `inline_max_size` key
**When** a small object is written
**Then** it is stored in the configured BlobStore exactly as today

#### Scenario: Invalid threshold
**Given** a negative or over-ceiling `inline_max_size`
**When** configuration loads
**Then** loading fails with EINVAL

### Requirement: Transparent Inline Read/Write

When enabled, objects with plaintext size at or below the threshold SHALL be readable identically through S3/native/FUSE paths without exposing storage layout.

#### Scenario: Small object round-trip
**Given** `inline_max_size=4096`
**When** a 1024-byte object is uploaded and fetched
**Then** content, metadata, checksum, and content hash match and no BlobStore read is needed

#### Scenario: Boundary overflow falls back
**Given** `inline_max_size=4096`
**When** a 4097-byte object is written
**Then** it is stored in the BlobStore and reads remain correct

### Requirement: Integrity, GC, and Versions

Inline payloads SHALL participate in content hashing, verify-on-read, refcounting, tombstones, version records, S3 metadata, and GC exactly like stored blobs.

#### Scenario: Corrupt inline payload
**Given** an inline object whose stored bytes are corrupted
**When** it is read with integrity verification enabled
**Then** verification fails and the object is not served as valid

#### Scenario: Delete and GC
**Given** an inline-only object whose last reference is deleted
**When** GC runs
**Then** its metadata is reclaimed without touching BlobStore or live referenced objects

### Requirement: Security and Replication Composition

Inline storage SHALL NOT bypass encryption at rest or metadata validation; when at-rest encryption is enabled inline payloads SHALL be encrypted, and metadata replication records SHALL enforce bounded inline sizes.

#### Scenario: Encrypted inline write
**Given** at-rest encryption is enabled and inline is enabled
**When** a small object is written
**Then** only ciphertext is persisted in metadata and reads decrypt transparently

#### Scenario: Oversized replicated metadata
**Given** a peer receives a metadata record claiming inline data above the configured ceiling
**When** it validates the record
**Then** it rejects the record with an explicit POSIX error instead of allocating unbounded memory

### Requirement: Compatibility and Default Preservation

Existing objects SHALL remain readable with inline disabled or enabled, and no protocol behavior may change outside the configured threshold.

#### Scenario: Upgrade existing node
**Given** existing blob-backed objects and `inline_max_size=0`
**When** the node is upgraded
**Then** reads/writes behave identically to before and no data migration occurs
