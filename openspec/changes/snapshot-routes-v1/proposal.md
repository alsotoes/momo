---
github_issue_id: 1578
github_issue_url: https://github.com/alsotoes/momo/issues/1578
github_issue_title: "feat(s3): expose per-bucket metadata snapshots through S3/HTTP routes (bucket-snapshots follow-up)"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low, design]
github_pr_id: 1681
---
# Change: Expose Bucket Snapshots Through the S3 Gateway

**PR:** https://github.com/alsotoes/momo/pull/1681

**Related Issues:** https://github.com/alsotoes/momo/issues/1578, https://github.com/alsotoes/momo/issues/1441, https://github.com/alsotoes/momo/issues/1457

## Why

Storage-level snapshots (#1441 per-bucket, #1457 whole-store) had no HTTP
surface, so S3 clients could not create, list, restore or drop them.

## What Changes

- Gateway capability `SnapshotStore` (consumer-side, asserted in `SetStore`)
  over the metadata snapshot API. The gateway's single configured bucket is the
  daemon namespace (bare keys), so the bucket snapshot maps onto whole-store
  metadata snapshots.
- Routes: `PUT /{bucket}?snapshot` (create, 200 XML), `GET /{bucket}?snapshots`
  (list, 200 XML), `POST /{bucket}?snapshot-restore&snapshot-id=…` (restore,
  200 XML `<Restored>N</Restored>`), `DELETE /{bucket}?snapshot&snapshot-id=…`
  (204). Missing id → 400 `InvalidArgument`; unknown id → 404 `NoSuchSnapshot`;
  `EINVAL`/`EFBIG` → 400; stores without the capability → 501 `NotImplemented`.
- Audit log lines on create/restore/delete; ids sanitized in errors.
- Tests: full-stack create/list/restore/delete against a CASStore; missing-id
  and unknown-id errors; 501 for unsupported stores; error-status mapping.

## Non-Goals

- No new config key; no metrics; restore stays namespace reconciliation (no
  blob copy, no new version records on versioned buckets).
