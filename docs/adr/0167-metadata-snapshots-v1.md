# 0167-metadata-snapshots-v1

## Status
Accepted

## Confidence
High

## Context
Whole-store metadata PITR needs scheduled metadata-only snapshots and
verification before restore.

## Decision
- Snapshot verification and restore: `CreateMetadataSnapshot` SHALL capture all namespace metadata bounded 10000 (`EFBIG`); `VerifyMetadataSnapshot` SHALL check header, item count, non-empty hashes (`ENOENT`/`EINVAL`); `RestoreMetadataSnapshot` SHALL verify then reconcile whole namespace metadata to snapshot and return restored count.
- Bounded scheduler retention: `StartMetadataSnapshots(interval, keep)` SHALL no-op for invalid values, create snapshots periodically, keep newest `keep` and prune older, and stop on Close; config keys validate interval>=0 and keep>=1.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1457
- PR: #1529
- Spec: `openspec/changes/metadata-snapshots-v1/`
- Blog: 

