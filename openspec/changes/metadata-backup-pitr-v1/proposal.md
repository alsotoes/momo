---
github_issue_id: 1457
github_issue_url: https://github.com/alsotoes/momo/issues/1457
github_issue_title: "feat(metadata): add scheduled metadata snapshots, PITR, and restore verification"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, design, triage]
github_pr_id:
---
# Change: Scheduled Metadata Snapshots, PITR, and Restore Verification

**PR:** https://github.com/alsotoes/momo/pull/1529

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1457 (business brief)
- https://github.com/alsotoes/momo/issues/1440 (metadata anti-entropy)
- https://github.com/alsotoes/momo/issues/1441 (bucket point-in-time snapshots)

## Why

`momo backup` and `restore` are manual BoltDB snapshot/file-copy operations. R6 v2 deferred automated snapshots, retention, and write-ahead/PITR recovery, leaving metadata recovery dependent on operator discipline. Nodes need bounded, scheduled, verifiable metadata snapshots and a tested restore path.

## What Changes

- Configurable periodic metadata snapshots (interval and retention, atomic rename, bounded disk use, enabled only by explicit config).
- Snapshot retention policy with safe pruning and metrics/health for last success, age, failure, and disk usage.
- A documented point-in-time restore procedure and automated restore verification (open database, validate buckets, verify metadata/checksum consistency).
- Design evaluation of a metadata write journal/WAL for crash/incremental recovery; v1 may ship snapshots + verification first, with WAL only if needed and specified.
- No blob bytes in metadata snapshots.

## Non-Goals

- Bucket-level point-in-time snapshots/restore (#1441).
- Shipping backups to external object storage or cross-cluster replication.
- Changing the existing `momo backup/restore` CLI contract without a compatibility path.

## Impact

- **Principles**: Self-Healing, Fast Recovery, Customer-Transparent Complexity.
- **Operations**: bounded RPO/RTO, restore drills, alertable snapshot health.
- **Config**: explicit snapshot interval/retention keys; default disabled or safe non-destructive defaults.
- **Data**: existing metadata remains readable; snapshots are self-contained BoltDB page streams.
