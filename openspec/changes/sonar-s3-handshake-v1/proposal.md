---
github_issue_id: 1666
github_issue_url: https://github.com/alsotoes/momo/issues/1666
github_issue_title: "fix(lint): reduce S3 handshake and ListObjectsV2 complexity"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium]
github_pr_id: 1667
---
# Change: S3 Handshake and ListObjectsV2 Cleanup

**PR:** https://github.com/alsotoes/momo/pull/1667

**Related Issues:** https://github.com/alsotoes/momo/issues/1666

## Why

`S3Communicator.HandshakeServer` has cognitive complexity 454 and
`FormatListObjectsV2XML` has complexity 24.

## What Changes

- Split `HandshakeServer` into request-read, auth, traversal/subresource,
  authorization, POST/GET/HEAD/DELETE dispatch, PUT routing and metadata
  preparation helpers.
- Split ListObjectsV2 XML loop into helpers.
- Add branch tests for auth, route, write-failure, checksum and body helpers.
