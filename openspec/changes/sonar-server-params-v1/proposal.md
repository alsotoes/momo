---
github_issue_id: 1658
github_issue_url: https://github.com/alsotoes/momo/issues/1658
github_issue_title: "fix(lint): group server rebalance and downgrade mode parameters"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low]
github_pr_id: 1659
---
# Change: Server Parameter Grouping and Rebalance Helpers

**PR:** https://github.com/alsotoes/momo/pull/1659

**Related Issues:** https://github.com/alsotoes/momo/issues/1658

## Why

SonarCloud flags `go:S8209` parameter grouping in `rebalanceCycle` and
`downgradeToServerSideMode`; editing `rebalanceCycle` also surfaces its
cognitive complexity 23 in golangci-lint.

## What Changes

- Group adjacent same-type parameters in `rebalanceCycle` and
  `downgradeToServerSideMode`.
- Split `rebalanceCycle` shed loop, probe guard and push/drop into helpers.
- Preserve warning logs, count guard and shed behavior.
