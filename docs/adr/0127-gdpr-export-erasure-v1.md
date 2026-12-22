# 0127-gdpr-export-erasure-v1

## Status
Proposed

## Confidence
Low

## Context
GDPR portability (Article 20) and erasure (Article 17) need more than manual metadata backup or per-tenant keys. Momo has no portable object archive format and no coordinated erasure workflow across replicas, versions, backups, snapshots, object-lock/legal holds, and crypto-shredding evidence.

## Decision
- Verified Portable Export: The system SHALL export a bucket or tenant into a streamable archive containing names, metadata, versions, and content blobs with per-entry checksums; import SHALL verify hashes before committing.
- Tenant Erasure Workflow: Tenant/bucket erasure SHALL remove or retire metadata, versions, tombstones, and eligible replicas/backups/snapshots, cooperate with crypto-shredding key destruction, and respect Object Lock/legal holds.
- Auditable and Bounded Execution: Export/erasure SHALL be streaming/bounded, produce audit/evidence records, and map failures to explicit POSIX/S3 errors.
- Protocol-Consistent Visibility: Export/erasure outcomes SHALL be consistent across S3/native/CLI surfaces where exposed, and protocol-specific tenant limitations SHALL be documented.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1461
- PR: #1532
- Spec: `openspec/changes/gdpr-export-erasure-v1/`
- Blog: 

