---
github_issue_id: 1672
github_issue_url: https://github.com/alsotoes/momo/issues/1672
github_issue_title: "fix(security): bound p2p and needle allocations against overflow"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [bug, security, automation, severity:high]
github_pr_id: 1673
---
# Change: Bound Allocation Sizes in P2P and Volume Paths

**PR:** https://github.com/alsotoes/momo/pull/1673

**Related Issues:** https://github.com/alsotoes/momo/issues/1672

## Why

CodeQL reports four `go/allocation-size-overflow` highs:
`needleCRC` allocates a frame from payload length, `RPC.Encode` allocates from
unbounded payload length, and `storeMetadataHint` allocates from unbounded
args length.

## What Changes

- Compute needle CRC32C incrementally without allocating a frame.
- Cap RPC payload at the 1 MiB frame limit before allocation; reject oversize
  sends/broadcasts with `EBADMSG`.
- Cap metadata-hint payload before allocation.
- Add boundary tests.
