# Tenant Key Rotation Data Path

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1445

Support rotating tenant at-rest keys in the encrypted blob path while keeping
old blobs readable until key retirement and failing closed after retirement.

## ADDED Requirements

### Requirement: Active-key rotation and retention

`RotateTenantKey` SHALL validate non-empty tenant/keyID and valid 64-hex key
(`EINVAL`), make the new key active for writes, and retain up to 8 key
versions for reads.

#### Scenario: Old blob readable after rotation

**Given** blob written under initial key
**When** RotateTenantKey adds k2
**Then** old blob still reads via retained key and new writes use k2

### Requirement: Fail-closed retirement

`RetireTenantKey` SHALL remove a key version; blobs only decryptable by it
SHALL fail closed; retiring the last key SHALL remove tenant access (`EACCES`);
unknown keyID SHALL return `ENOENT`.

#### Scenario: Retired key refuses old blob

**Given** blob written under retired key with only k2 retained
**When** GetBlobForTenant reads old blob
**Then** it fails closed while k2 blobs remain readable
