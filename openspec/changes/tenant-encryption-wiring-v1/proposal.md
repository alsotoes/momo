---
github_issue_id: 1444
github_issue_url: https://github.com/alsotoes/momo/issues/1444
github_issue_title: "feat(crypto): wire per-tenant at-rest encryption keys into the write/read path"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:high, security]
github_pr_id:
---
# Change: Per-Tenant At-Rest Encryption Store

**PR:** https://github.com/alsotoes/momo/pull/1521

**Related Issues:** https://github.com/alsotoes/momo/issues/1444, https://github.com/alsotoes/momo/issues/1445

## Why

The daemon derived one node-wide at-rest key; tenant master keys were not
selected per object. Wrong-tenant or missing-key access must fail closed.

## What Changes

- `storage.TenantEncryptedBlobStore` wraps a BlobStore with explicit
  per-tenant key map and a legacy node-wide default cipher. Tenant physical
  namespace is `t-<hex tenantID>-<hash>` (no path traversal); identical
  content hashes are separated per tenant and cross-tenant reads cannot see
  another tenant's blob.
- Explicit APIs: `PutBlobForTenant`, `GetBlobForTenant`,
  `DeleteBlobForTenant`; legacy `PutBlob`/`GetBlob` use the default cipher;
  `GetBlobForTenant` falls back to legacy node-wide blob when the tenant copy
  is absent (compatibility, no silent re-encryption). Missing/invalid tenant
  key fails closed (`EACCES`/`EINVAL`).
- Constructor validates inner/key hex/tenant id; streaming encryption and
  decryption carry panic recovery; restart persistence through inner store.
- Tests: per-tenant write/read, cross-tenant denial, missing key, legacy
  fallback, restart, validation. Docs/OpenSpec/ADR no-blog.
- Integration boundary: server/S3 tenant callers can invoke the explicit
  tenant methods; remaining native/S3 metadata binding and rotation hooks are
  tracked with #1445.

## Non-Goals

- No content-hash/on-disk format change, no silent re-encryption, no changing
  native protocol tenant identity limits (documented honestly).
