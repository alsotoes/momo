---
github_issue_id: 1664
github_issue_url: https://github.com/alsotoes/momo/issues/1664
github_issue_title: "fix(lint): reduce detailed health handler complexity"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low]
github_pr_id: 1665
---
# Change: Detailed Health Handler Cleanup

**PR:** https://github.com/alsotoes/momo/pull/1665

**Related Issues:** https://github.com/alsotoes/momo/issues/1664

## Why

SonarCloud flags `MetricsCollector.detailedHealthHandler` cognitive complexity 44.

## What Changes

- Move `ScrubHealth` and `DetailedHealthResponse` to package-level types.
- Extract disk, cluster, scrub, leases, state and optional-provider health
  helpers.
- Add branch tests for health providers and states.
