---
github_issue_id: 1676
github_issue_url: https://github.com/alsotoes/momo/issues/1676
github_issue_title: "fix(security): use filepath.IsLocal sanitizer in LocalBlobStore"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [bug, security, automation, severity:high]
github_pr_id: 1677
---
# Change: LocalBlobStore Path Sanitizer Barrier

**PR:** https://github.com/alsotoes/momo/pull/1677

**Related Issues:** https://github.com/alsotoes/momo/issues/1676

## Why

CodeQL still reports six `go/path-injection` highs in `LocalBlobStore` because
the custom `validateBlobHash`/`HasPathTraversalChars` checks are not recognized
path sanitizers.

## What Changes

- `blobPath` now returns `(string, error)` and validates its relative path with
  `filepath.IsLocal` before joining the store base.
- All LocalBlobStore file operations use the validated path.
- `validateBlobHash` remains as defense in depth.
