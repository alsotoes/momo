---
github_issue_id: 1458
github_issue_url: https://github.com/alsotoes/momo/issues/1458
github_issue_title: "feat(momofs): add POSIX byte-range writes, mmap, and distributed locks"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:high, design]
github_pr_id:
---
# Change: POSIX Coherence Phase 1 Lock Manager

**PR:** https://github.com/alsotoes/momo/pull/1536

**Related Issues:** https://github.com/alsotoes/momo/issues/1458

## Why

FUSE POSIX advisory byte-range locking needs a bounded local lock manager before
mount/distributed integration.

## What Changes

- `momofs.LockManager`: shared/exclusive byte-range locks per path with owner
  identity, lease expiry (expired locks ignored/released on access), Renew,
  Unlock, ActiveLocks; conflict `EAGAIN`, missing `ENOENT`, invalid args/range
  `EINVAL`; overlaps including zero-length to EOF.
- Tests shared/exclusive/overlap/expiry/renew/same-owner/validation.
- Docs/OpenSpec/ADR no-blog. Full FUSE byte-range write/mmap materialization,
  scrub/GC coexistence and cross-node distributed lock coordination remain
  follow-up phase (tracked in tasks).

## Non-Goals

- No mount/runtime FUSE wiring in phase 1, no new dependency, no cluster lock
  service.
