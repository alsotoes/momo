---
github_issue_id: 1445
github_issue_url: https://github.com/alsotoes/momo/issues/1445
github_issue_title: "feat(security): wire key rotation into the data path and real secret providers"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:high, security]
github_pr_id:
---
# Change: Tenant Key Rotation in the Encrypted Blob Path

**PR:** https://github.com/alsotoes/momo/pull/1522

**Related Issues:** https://github.com/alsotoes/momo/issues/1445, https://github.com/alsotoes/momo/issues/1444

## Why

Rotation primitives existed, but the tenant-scoped encrypted store had a single
key per tenant and no way to add a new active key while retaining old keys for
decryption or to retire a key fail-closed.

## What Changes

- `TenantEncryptedBlobStore.RotateTenantKey(tenantID, keyID, keyHex)` prepends a
  new active key version (bounded to 8) and writes use it under a key-versioned
  namespace `t-<hex tenant>-<hex keyID>-<hash>`.
- `RetireTenantKey(tenantID, keyID)` removes a version; blobs encrypted only
  under it fail closed (`ENOENT`/`EACCES`); retiring the last key removes the
  tenant (crypto-shredding); rotation validates key hex/keyID (`EINVAL`).
- Reads try retained key versions (using physical key presence) then legacy
  fallback; no silent re-encryption. Tests cover rotate read-old/write-new,
  retire old fail-closed, retire last key, validation.
- KeyRegistry/secret-provider config loading and server metadata binding remain
  follow-up integration; this wires rotation into the tenant blob data path.

## Non-Goals

- No automatic background re-encryption job, no on-disk format change for
  legacy blobs, no new dependency.
