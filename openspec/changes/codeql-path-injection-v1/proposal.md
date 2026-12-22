---
github_issue_id: 1668
github_issue_url: https://github.com/alsotoes/momo/issues/1668
github_issue_title: "fix(security): validate blob hashes in LocalBlobStore"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [bug, security, automation, severity:high]
github_pr_id: 1671
---
# Change: Strict Blob Hash Validation in LocalBlobStore

**PR:** https://github.com/alsotoes/momo/pull/1671

**Related Issues:** https://github.com/alsotoes/momo/issues/1668

## Why

CodeQL reported six `go/path-injection` high alerts in `LocalBlobStore`.
`common.HasPathTraversalChars` rejects separators and the exact string `..`,
but `blobPath` slices fixed offsets from the hash into path components. Hashes
such as `......` or `aa..bb` create `..` components and escape `base/blobs`.

## What Changes

- Add `validateBlobHash` requiring a non-empty safe alphabet (`A-Za-z0-9_-`).
- Use it in every `LocalBlobStore` filesystem operation.
- Add traversal regression tests covering `......`, `aa..bb`, separators,
  empty names, NUL bytes and dotted names.
