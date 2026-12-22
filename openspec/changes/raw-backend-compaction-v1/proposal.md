---
github_issue_id: 1460
github_issue_url: https://github.com/alsotoes/momo/issues/1460
github_issue_title: "feat(storage): reclaim deleted space on the raw block backend"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium, design]
github_pr_id:
---
# Change: Raw Backend Space Reclamation

**PR:** https://github.com/alsotoes/momo/pull/1516

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1460 (tracking)

## Why

RawBlobStore used a bump allocator that never reclaimed deleted extents, so
churn could exhaust the device. Deleted space must become reusable without
losing live blobs or breaking restart recovery.

## What Changes

- Persisted free-extent list in `raw_free` bbolt bucket: `DeleteBlob` returns
  the deleted extent to the list and coalesces adjacent extents; startup loads
  extents; free list is committed atomically with allocation table changes.
- `PutBlob` spools input to a temp file (known length), reuses the first
  fitting free extent (splitting remainder) or bumps `nextOffset`; writes data
  before committing allocation/free-list in one bbolt transaction. Crash before
  commit leaks at most the new region, never corrupts live allocations; crash
  recovery is from persisted alloc/free tables. Oversized-object and overflow
  validation preserved; ENOSPC maps to POSIX ENOSPC.
- `SpaceUsage()` reports live, reusable free, fragmented, capacity bytes;
  `CASStore.RawSpaceStats()` forwards; Prometheus `momo_raw_{used,free,fragmented,capacity}_bytes`.
- Dedup/idempotency unchanged (existing hash no-op). Docs/OpenSpec/ADR/blog.

## Non-Goals

- No on-disk blob format change, no online rewriting compaction pass (free-list
  reuse is the bounded reclamation), no new dependency.
