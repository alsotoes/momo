---
github_issue_id: 1413
github_issue_url: https://github.com/alsotoes/momo/issues/1413
github_issue_title: "feat(storage): configurable max object size with S3-style ceilings"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation]
github_pr_id:
---
# Change: Configurable Max Object Size

**PR:** https://github.com/alsotoes/momo/pull/1415

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1413 (business brief)
- https://github.com/alsotoes/momo/issues/1414 (FUSE streaming follow-up)
- https://github.com/alsotoes/momo/issues/1403 (umbrella: adaptive systems maturity)

## Why

The 1 GiB object limit is a compile-time constant enforced independently in
storage, the S3 gateway, the server, and the client. Large-object workloads
cannot use the cluster without a rebuild, and raising only one layer would let
the server accept data a backend then rejects.

## What Changes

- `[storage] max_object_size` (bytes, default 1 GiB, ceiling 5 TiB).
- S3 semantics: single PUT ≤ 5 GiB, part ≤ 5 GiB, multipart object ≤ configured
  max.
- One resolved `common.ObjectLimits` consumed by storage backends, the S3
  communicator, server validation, and the client pre-check.
- FUSE keeps a separate, memory-safe 1 GiB cap (programmatic
  `momofs.WithMaxObjectSize`) until its streaming rewrite lands (#1414); no
  config key is exposed until that path can honour it.

## Non-Goals

- FUSE streaming rewrite (follow-up #1414).
- Per-bucket or per-tenant object-size ceilings.
- Wire-format changes: the 64-byte size field already parses int64.
