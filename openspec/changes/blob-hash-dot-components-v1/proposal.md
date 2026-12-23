---
github_issue_id: 1670
github_issue_url: https://github.com/alsotoes/momo/issues/1670
github_issue_title: "fix(security): allow striped hash names while preserving traversal guard"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [bug, security, automation, severity:high]
github_pr_id: 1671
---
# Change: Allow Dot-Segment Safe Blob Hashes

**PR:** https://github.com/alsotoes/momo/pull/1671

**Related Issues:** https://github.com/alsotoes/momo/issues/1670

## Why

Striped large objects store stripe blobs as `hash.stripe.N`. The first strict
validator rejected all dots, breaking striping. The traversal guard only needs
to reject path components that resolve to `.` or `..`.

## What Changes

- Allow `.` in blob hashes.
- Reject any full hash or fixed `blobPath` component equal to `.` or `..`.
- Add valid striped/dotted hash tests and aligned traversal tests.
