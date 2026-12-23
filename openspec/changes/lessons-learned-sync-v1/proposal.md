---
github_issue_id: 1590
github_issue_url: https://github.com/alsotoes/momo/issues/1590
github_issue_title: "docs: sync LESSONS_LEARNED.md status, remove duplicate sections, link tracking issues"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation]
github_pr_id: 1678
---
# Change: Sync LESSONS_LEARNED.md With Shipped State

**PR:** https://github.com/alsotoes/momo/pull/1678

**Related Issues:** https://github.com/alsotoes/momo/issues/1590

## Why

`docs/CORE/LESSONS_LEARNED.md` still repeats Ceph items 2-6 and Lustre item 7,
numbers collide (two items 5 and 6 in the Ceph section), and claims features are
missing ("MomoFS has no snapshots", no versioning) that shipped months ago.
The priority summary tables list implemented items as future work.

## What Changes

- Remove duplicated sections; renumber cleanly Ceph 1-6, Lustre 7-12,
  ScyllaDB 13-17, IPFS 18-22 (pinning lives once, in IPFS).
- Add a `**Status**` line to every item: implemented (artifact-linked),
  partial or missing (tracking-issue-linked).
- Replace stale claims; rebuild the summary into Implemented / In progress /
  Missing tables; keep the "Not Worth Implementing" table with revisit notes
  for kernel POSIX client (#1641) and RDMA (#1642).

## Non-Goals

- No code change; no roadmap re-prioritization beyond reflecting actual state.
