---
github_issue_id: 1461
github_issue_url: https://github.com/alsotoes/momo/issues/1461
github_issue_title: "feat(security): add portable export archives and verifiable tenant erasure"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:high, security, design]
github_pr_id:
---
# Change: Portable Tenant Archive and Verified Erasure

**PR:** https://github.com/alsotoes/momo/pull/1532

**Related Issues:** https://github.com/alsotoes/momo/issues/1461

## Why

GDPR tenant export/erasure needs a portable verifiable archive and explicit
erasure verification.

## What Changes

- `ExportTenantArchive` exports tenant-prefixed (`tenantID/`) objects with
  content base64 and sha256 checksums as JSON, bounded 1000 objects / 16 MiB
  (`EFBIG`), validates tenant id (`EINVAL`).
- `VerifyTenantArchive` validates JSON/version/tenant/count/base64 and per-object
  sha256 checksums (`EBADMSG`/integrity mismatch); `EraseTenant` deletes
  tenant-prefixed namespace objects + tenant config; `VerifyTenantErased`
  checks no residual namespace/config (`EBUSY`).
- Tests export/verify/tamper/erase/validation; docs/OpenSpec/ADR no-blog.
  Object-level tenant binding beyond namespace prefix and encrypted archive
  wrapping are follow-up integration.

## Non-Goals

- No full-cluster archive protocol, no re-encryption of archives, no new
  dependency.
