---
title: "Raw Backend Reuses Deleted Extents"
date: "2026-12-15T05:09:52Z"
draft: false
post_type: architecture
tags:
  - storage
  - raw
  - allocator
  - compaction
categories:
  - storage
summary: "Reclaim deleted raw-device space with a persisted coalescing free list: spooled writes reuse the first fitting extent, DB updates commit atomically, and metrics expose used/free/fragmented/capacity bytes."
artifacts: [{type: spec, path: openspec/changes/raw-backend-compaction-v1}, {type: issue, id: "1460"}]
related: ["110-one-background-budget"]
difficulty: "intermediate"
pattern: "free-extent-reuse"
teaches:
  - "Why reuse needs known length before allocation"
  - "Why data-write-before-DB-commit is crash-safe"
  - "How adjacent extents coalesce"
---

Raw device space ran out under churn because deletion only removed allocation
entries. Reusing freed extents keeps long-lived devices healthy without changing
the record format.

## The Real Problem

`RawBlobStore` assigned every blob a bump offset and never reclaimed deleted
ranges. Churn leaked space until the device filled.

## The Solution

- **Persisted free list**: `DeleteBlob` returns the extent to the `raw_free`
  bucket and coalesces adjacent free extents.
- **Known-length writes**: `PutBlob` spools content to a temp file, then
  reuses the first fitting extent (splitting any remainder) or extends the
  high-water offset.
- **Crash safety**: data is written before the allocation/free-list commit in a
  single bbolt transaction. A crash before commit leaks at most the new region
  and never corrupts a live allocation; restart reloads both tables.
- **Telemetry**: `SpaceUsage()` and `momo_raw_{used,free,fragmented,capacity}_bytes`
  expose accounting; dedup, EFBIG, overflow, and ENOSPC semantics remain.

## The Principle

> Reclaim by reusing persisted extents before bumping the allocator; write data
> before committing metadata so crashes leak space, never corrupt live data.

## How We Verified

Reuse keeps capacity bounded, adjacent deletes coalesce, restart preserves
reusable extents, missing deletes add no free space, existing raw tests and
metrics tests pass; build/vet/gofmt/lint and documentation validators pass.

## References

- `openspec/changes/raw-backend-compaction-v1/`
- `docs/GUIDES/CONFIGURATION.md` (raw backend section)
- `docs/ARCHITECTURE.md`
- Tracking issue: https://github.com/alsotoes/momo/issues/1460
