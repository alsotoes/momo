# 0162-rotation-wiring-v1

## Status
Proposed

## Confidence
Medium

## Context
Rotation primitives existed, but the tenant-scoped encrypted store had a single
key per tenant and no way to add a new active key while retaining old keys for
decryption or to retire a key fail-closed.

## Decision
- Active-key rotation and retention: `RotateTenantKey` SHALL validate non-empty tenant/keyID and valid 64-hex key (`EINVAL`), make the new key active for writes, and retain up to 8 key versions for reads.
- Fail-closed retirement: `RetireTenantKey` SHALL remove a key version; blobs only decryptable by it SHALL fail closed; retiring the last key SHALL remove tenant access (`EACCES`); unknown keyID SHALL return `ENOENT`.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Partial
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1445
- PR: #1522
- Spec: `openspec/changes/rotation-wiring-v1/`
- Blog: 

