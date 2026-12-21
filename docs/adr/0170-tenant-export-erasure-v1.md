# 0170-tenant-export-erasure-v1

## Status
Proposed

## Confidence
Low

## Context
GDPR tenant export/erasure needs a portable verifiable archive and explicit
erasure verification.

## Decision
- Export and verify: `ExportTenantArchive(tenantID)` SHALL export tenant-prefixed objects with base64 content and sha256 checksums bounded 1000 objects/16 MiB (`EFBIG`) and reject invalid tenant ids (`EINVAL`); `VerifyTenantArchive` SHALL reject malformed/checksum-mismatched archives.
- Verified erasure: `EraseTenant` SHALL delete tenant-prefixed namespace objects and tenant config returning deleted count; `VerifyTenantErased` SHALL pass only when both absent (`EBUSY` otherwise); invalid tenant ids `EINVAL`.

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
- PR: 
- Spec: `openspec/changes/tenant-export-erasure-v1/`
- Blog: 

