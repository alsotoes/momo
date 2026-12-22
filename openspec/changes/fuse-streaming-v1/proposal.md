---
github_issue_id: 1414
github_issue_url: https://github.com/alsotoes/momo/issues/1414
github_issue_title: "refactor(momofs): stream FUSE writes to lift the in-memory object cap"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation]
github_pr_id:
---
# Change: Stream FUSE Writes Instead of Buffering the Object

**PR:** https://github.com/alsotoes/momo/pull/1431

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1414 (business brief)
- https://github.com/alsotoes/momo/issues/1413 (configurable max object size)

## Why

`momofs.Create` reads the whole content into memory (`io.ReadAll` bounded by
the object cap) before hashing and storing. That makes the FUSE path OOM-prone
and forces a separate 1 GiB FUSE cap even though the storage limit can be much
larger.

## What Changes

- Stream the incoming content to a temporary spool file while hashing it.
- Persist from the spool without loading the object into memory.
- Remove the full-object allocation and the separate FUSE cap after the
  streaming path is proven; FUSE then honours `[storage] max_object_size`.
- Clean up the spool on success, error, cancellation, and crash recovery.

## Non-Goals

- Changing POSIX semantics, delta encoding, or momofs caching.
- Raising the default object size.
- FUSE range/partial writes.
