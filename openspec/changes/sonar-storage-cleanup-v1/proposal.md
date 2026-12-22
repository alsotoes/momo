---
github_issue_id: 1650
github_issue_url: https://github.com/alsotoes/momo/issues/1650
github_issue_title: "fix(lint): reduce storage complexity and remove context field"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium]
github_pr_id: 1651
---
# Change: Storage Complexity and Context Cleanup

**PR:** https://github.com/alsotoes/momo/pull/1651

**Related Issues:** https://github.com/alsotoes/momo/issues/1650

## Why

SonarCloud flags a `context.Context` struct field in `encrypted_blobstore` and
high cognitive complexity in `ApplyTombstone` and `CASStore.List`.

## What Changes

- Replace `ctxReader`'s context field with a cancellation channel and error
  accessor captured from the constructor context.
- Split tombstone application and list metadata decoding into focused helpers.
- Add regression tests for cancellation, tombstones, pins and corrupt metadata.
