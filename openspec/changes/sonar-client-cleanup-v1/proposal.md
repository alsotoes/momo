---
github_issue_id: 1652
github_issue_url: https://github.com/alsotoes/momo/issues/1652
github_issue_title: "fix(lint): refactor client Connect and parameter grouping"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium]
github_pr_id: 1653
---
# Change: Client API Cleanup

**PR:** https://github.com/alsotoes/momo/pull/1653

**Related Issues:** https://github.com/alsotoes/momo/issues/1652

## Why

SonarCloud flags `client.Connect` cognitive complexity 55, too many parameters
on `Connect`/`ConnectStream`, and ungrouped same-type string parameters on
`Connect`, `ConnectStream`, and `Download`.

## What Changes

- Introduce `ConnectOptions` and `StreamOptions` structs and update callers in
  client, server, momo CLI and tests.
- Split `Connect` into encryption, dial, splay placement, payload, metadata,
  send and cleanup helpers; split `Download` into cache, request and reader
  helpers.
- Group consecutive string parameters on `Download` and `ConnectStream`.
