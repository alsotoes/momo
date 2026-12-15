# 0134-inline-small-files-v1

## Status
Proposed

## Confidence
Low

## Context
Every object, including tiny files, incurs a separate BlobStore read/write. Most object-storage workloads are small objects. Following Ceph Data-on-MDT and Lustre inline small files, small payloads can live inline in object metadata to cut backend round-trips, provided metadata bounds, encryption, replication, and GC stay explicit.

The earlier draft (`openspec/changes/inline-small-files-v1/spec.md`) predates R6 metadata replication and R8 tenancy and assumed a new-cluster default; this change replaces it with a bounded, opt-in, default-preserving design.

## Decision
- Opt-In Bounded Threshold: The storage config SHALL support `[storage] inline_max_size` in bytes, default `0` (disabled), and SHALL reject negative, non-integer, or over-ceiling values at load.
- Transparent Inline Read/Write: When enabled, objects with plaintext size at or below the threshold SHALL be readable identically through S3/native/FUSE paths without exposing storage layout.
- Integrity, GC, and Versions: Inline payloads SHALL participate in content hashing, verify-on-read, refcounting, tombstones, version records, S3 metadata, and GC exactly like stored blobs.
- Security and Replication Composition: Inline storage SHALL NOT bypass encryption at rest or metadata validation; when at-rest encryption is enabled inline payloads SHALL be encrypted, and metadata replication records SHALL enforce bounded inline sizes.
- Compatibility and Default Preservation: Existing objects SHALL remain readable with inline disabled or enabled, and no protocol behavior may change outside the configured threshold.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1462
- PR: 
- Spec: `openspec/changes/inline-small-files-v1/`
- Blog: 

