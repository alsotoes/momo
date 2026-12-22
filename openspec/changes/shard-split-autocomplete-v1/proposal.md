---
github_issue_id: 1519
github_issue_url: https://github.com/alsotoes/momo/issues/1519
github_issue_title: "feat(metadata): automate shard split completion and migration verification"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, design]
github_pr_id:
---
# Change: Verified Auto-Complete for Metadata Shard Splits

**PR:** https://github.com/alsotoes/momo/pull/1523

**Related Issues:** https://github.com/alsotoes/momo/issues/1519, https://github.com/alsotoes/momo/issues/1452

## Why

#1452 left `CompleteSplit` manual with no verification. Operators need a checked
commit path and opt-in auto-complete without background goroutines.

## What Changes

- `Ring.VerifySplit` checks migrating state, pending count/shard vector, nodes,
  and a bounded 64-key sample of non-empty migration replica unions.
- `Ring.CompleteIfVerified` commits only after verification; provider
  `MigrationStatus()` returns state+error and `AutoCompleteSplit()` commits only
  when `[momofs] metadata_shard_split_auto_complete` is enabled.
- PutMetadata split trigger also attempts verified auto-complete; failures log.
- Tests: verify without split, verify+complete, status/auto-complete disabled and
  enabled; config/docs/OpenSpec/ADR no-blog.

## Non-Goals

- No background scheduler/goroutine, no per-record migration ledger (union
  writes + repair converge), no metadata format change.
