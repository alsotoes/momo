---
github_issue_id: 1462
github_issue_url: https://github.com/alsotoes/momo/issues/1462
github_issue_title: "feat(storage): store small blobs inline in object metadata (Data-on-MDT)"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, design, triage]
github_pr_id:
---
# Change: Inline Small Files (Data-on-MDT)

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1462 (business brief)
- https://github.com/alsotoes/momo/issues/1426 (compression wrapper order)
- https://github.com/alsotoes/momo/issues/1427 (erasure coding)
- https://github.com/alsotoes/momo/issues/1463 (progressive layout)

## Why

Every object, including tiny files, incurs a separate BlobStore read/write. Most object-storage workloads are small objects. Following Ceph Data-on-MDT and Lustre inline small files, small payloads can live inline in object metadata to cut backend round-trips, provided metadata bounds, encryption, replication, and GC stay explicit.

The earlier draft (`openspec/changes/inline-small-files-v1/spec.md`) predates R6 metadata replication and R8 tenancy and assumed a new-cluster default; this change replaces it with a bounded, opt-in, default-preserving design.

## What Changes

- `[storage] inline_max_size` (bytes, default `0` = disabled), validated to a small bounded ceiling (initial 64 KiB, tunable only by validation review).
- Eligible objects at or below the threshold are stored inline in the CAS metadata path; readers resolve inline payloads transparently across S3/native/FUSE.
- Integrity/refcount/version/tombstone/S3-metadata/GC behavior composes with inline payloads; the content SHA-256 remains the addressing key.
- Encryption at rest wraps inline payloads too; when encryption is enabled inline storage cannot store plaintext. Compression/EC composition is documented (inline is generally below EC/compression thresholds and must not bypass verify-on-read).
- Inline payloads are bounded in metadata replication records/quorum payloads; if an object grows beyond the threshold, it spills to BlobStore on rewrite/flush with explicit semantics.

## Non-Goals

- Large-object layout/striping (#1463).
- Auto-enabling inline storage via learned cluster state in v1.
- Changing wire protocols or content hashes.

## Impact

- **Principles**: Customer-Transparent Complexity, Multi-Backend, Cloud/HPC readiness.
- **Performance**: fewer backend round-trips for small objects; bounded metadata growth.
- **Compatibility**: disabled by default; existing blobs unchanged; opt-in per node/config.
