---
github_issue_id: 1654
github_issue_url: https://github.com/alsotoes/momo/issues/1654
github_issue_title: "fix(lint): reduce common config and CRUSH complexity"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium]
github_pr_id: 1655
---
# Change: Common Config and CRUSH Complexity Cleanup

**PR:** https://github.com/alsotoes/momo/pull/1655

**Related Issues:** https://github.com/alsotoes/momo/issues/1654

## Why

SonarCloud flags high cognitive complexity in `GetConfig` (138),
`loadGlobalConfig` (77), `loadStorageConfig` (40), `loadDaemons` (34) and
`ClusterMap.Placement` (37).

## What Changes

- Add shared optional INI-section/mode-list helpers and split config loading
  into focused base, storage/network, policy, feature, audit and global helpers.
- Split CRUSH placement into eligibility, scoring, flat and failure-domain
  selection helpers.
- Preserve defaults, validation messages, config ordering and placement
  determinism.
