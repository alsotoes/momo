---
github_issue_id: 1460
github_issue_url: https://github.com/alsotoes/momo/issues/1460
github_issue_title: "feat(storage): reclaim deleted space on the raw block backend"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, design, triage]
github_pr_id:
---
# Change: Reclaim Deleted Space on the Raw Block Backend

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1460 (business brief)
- https://github.com/alsotoes/momo/issues/1439 (recovery QoS)
- https://github.com/alsotoes/momo/issues/1413 (object-size limits)

## Why

`RawBlobStore` uses a bump allocator and never reclaims deleted blob space (`src/storage/raw_blobstore.go` notes a future compaction pass). Deleted/replaced objects fragment the device and can exhaust it despite free logical space; volume/adaptive backends already punch holes.

## What Changes

- Add space reclamation to the raw backend: extent/free-list reuse and/or crash-safe compaction, preserving the `raw_alloc` allocation table and restart recovery.
- Provide bounded/background maintenance with progress and space metrics; clear ENOSPC behavior when the device is full.
- Preserve dedup/idempotent PutBlob and oversized-object guard using configured limits.

## Non-Goals

- Changing the raw blob on-disk representation without versioned migration.
- Replacing volume/adaptive backends with raw storage.

## Impact

- **Principles**: Multi-Backend, Fast Recovery, adaptive capacity/homeostasis.
- **Storage**: freed space becomes reusable after deletion; existing live blobs remain readable across restart.
- **Operations**: exposes used/free/fragmented bytes and compaction health.
