---
github_issue_id: 1465
github_issue_url: https://github.com/alsotoes/momo/issues/1465
github_issue_title: "feat(metadata): add filtered metadata search and secondary indexes"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low, design]
github_pr_id:
---
# Change: Bounded Filtered Metadata Search

**PR:** https://github.com/alsotoes/momo/pull/1525

**Related Issues:** https://github.com/alsotoes/momo/issues/1465

## Why

Clients could only list every metadata entry; filtered name/size/time/hash
queries needed a bounded API.

## What Changes

- `storage.MetadataFilter` (Prefix, Suffix, Hash, MinSize/MaxSize, FromTime/
  ToTime inclusive Unix ns, Limit default 100 cap 1000) validated ranges
  (`EINVAL`).
- `CASStore.SearchMetadata` scans namespace in sorted key order at most Limit
  hits, skips tombstones, returns deterministic `FileMetadata` with size/path/
  modtime; no new on-disk index/schema (bounded scan).
- Tests: prefix/suffix, size, time, hash, limit, validation; docs/OpenSpec/ADR
  no-blog; secondary persistent indexes deferred until measured need.

## Non-Goals

- Persistent secondary index buckets (write amplification/migration), unbounded
  scans, new dependency.
