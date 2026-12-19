# Per-Tenant At-Rest Encryption Store

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1444

Choose tenant at-rest keys explicitly and fail closed on missing keys or
cross-tenant access while preserving legacy node-wide blobs.

## ADDED Requirements

### Requirement: Tenant-scoped key and namespace

`TenantEncryptedBlobStore` SHALL encrypt tenant blobs with the tenant's cipher
under namespace `t-<hex tenantID>-<hash>` and SHALL validate inner store, key
hex and non-empty tenant ids (`EINVAL`).

#### Scenario: Tenant write/read round-trip

**Given** an armed store with tenant-a key
**When** PutBlobForTenant then GetBlobForTenant run
**Then** the original plaintext is returned

#### Scenario: Cross-tenant denial

**Given** tenant-a stored blob h1
**When** tenant-b calls GetBlobForTenant("tenant-b","h1")
**Then** the read fails (ENOENT), never decrypting tenant-a data

### Requirement: Missing key fails closed

Missing tenant encryption key SHALL fail tenant put/get with `EACCES`.

#### Scenario: Unknown tenant refused

**Given** tenant unknown has no key
**When** GetBlobForTenant/PutBlobForTenant run
**Then** both fail with `EACCES`

### Requirement: Legacy fallback and restart

Legacy node-wide blobs SHALL remain readable with the default cipher through
GetBlobForTenant fallback; tenant blobs SHALL survive store close/reopen.

#### Scenario: Legacy compatibility

**Given** a legacy PutBlob body
**When** GetBlobForTenant reads it after tenant copy absence
**Then** it decrypts with the default cipher

#### Scenario: Restart persistence

**Given** tenant blob stored and store closed/reopened
**When** GetBlobForTenant runs
**Then** plaintext is recovered
