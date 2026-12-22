# 0161-tenant-encryption-wiring-v1

## Status
Proposed

## Confidence
Medium

## Context
The daemon derived one node-wide at-rest key; tenant master keys were not
selected per object. Wrong-tenant or missing-key access must fail closed.

## Decision
- Tenant-scoped key and namespace: `TenantEncryptedBlobStore` SHALL encrypt tenant blobs with the tenant's cipher under namespace `t-<hex tenantID>-<hash>` and SHALL validate inner store, key hex and non-empty tenant ids (`EINVAL`).
- Missing key fails closed: Missing tenant encryption key SHALL fail tenant put/get with `EACCES`.
- Legacy fallback and restart: Legacy node-wide blobs SHALL remain readable with the default cipher through GetBlobForTenant fallback; tenant blobs SHALL survive store close/reopen.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Partial
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1444
- PR: #1521
- Spec: `openspec/changes/tenant-encryption-wiring-v1/`
- Blog: 

