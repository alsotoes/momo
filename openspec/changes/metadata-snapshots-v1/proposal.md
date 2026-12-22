---
github_issue_id: 1457
github_issue_url: https://github.com/alsotoes/momo/issues/1457
github_issue_title: "feat(metadata): add scheduled metadata snapshots, PITR, and restore verification"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:high, design]
github_pr_id:
---
# Change: Scheduled Metadata Snapshots and Restore Verification

**PR:** https://github.com/alsotoes/momo/pull/1529

**Related Issues:** https://github.com/alsotoes/momo/issues/1457, https://github.com/alsotoes/momo/issues/1441

## Why

Whole-store metadata PITR needs scheduled metadata-only snapshots and
verification before restore.

## What Changes

- `CreateMetadataSnapshot` captures all namespace metadata bounded 10000
  objects (`EFBIG`); `ListMetadataSnapshots`, `VerifyMetadataSnapshot`
  (header/item count/non-empty hashes; `ENOENT`/`EINVAL`), `RestoreMetadataSnapshot`
  (verifies first, reconciles whole namespace to snapshot), `DeleteMetadataSnapshot`.
- `[storage] metadata_snapshot_interval_seconds` (0 disabled default) and
  `metadata_snapshot_keep` (default 7, >=1; invalid `EINVAL`); scheduler ticker
  creates snapshots and prunes oldest beyond keep; stops on `Close`.
- Tests create/verify/restore/delete/validation/retention/cancel; docs/conf/
  OpenSpec/ADR no-blog. Blob presence verification and S3 PITR route are
  follow-up integration.

## Non-Goals

- Blob deletion/copying, whole bbolt file copy, S3 HTTP route, new dependency.
