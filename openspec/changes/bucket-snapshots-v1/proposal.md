---
github_issue_id: 1441
github_issue_url: https://github.com/alsotoes/momo/issues/1441
github_issue_title: "feat(s3): add per-bucket point-in-time snapshots and restore"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium, design]
github_pr_id:
---
# Change: Per-Bucket Metadata Snapshots and Restore

**PR:** https://github.com/alsotoes/momo/pull/1527

**Related Issues:** https://github.com/alsotoes/momo/issues/1441

## Why

Per-bucket point-in-time restore needed an immutable metadata snapshot without
duplicating immutable CAS blobs.

## What Changes

- New `bucket_snapshots`/`bucket_snapshot_items` bbolt buckets store snapshot
  headers and per-object metadata (name/hash/size/remote_path/modtime) for
  names under `bucket + "/"`; bounded 10000 objects (`EFBIG`), bucket validation
  rejects empty/slash (`EINVAL`).
- `CreateBucketSnapshot`, `ListBucketSnapshots`, `RestoreBucketSnapshot`
  (reconciles namespace: removes newer bucket names, restores snapshot entries +
  metadata/tombstone cleanup; returns restored count; missing `ENOENT`), and
  `DeleteBucketSnapshot` (metadata only).
- Tests create/restore/delete/validation; docs/OpenSpec/ADR no-blog. S3 route
  exposure remains follow-up integration; blobs are never copied/deleted.

## Non-Goals

- Blob copies or deletion on restore, whole-node bolt file snapshots, S3 HTTP
  route wiring, new dependency.
