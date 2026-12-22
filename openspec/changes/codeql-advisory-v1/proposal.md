---
github_issue_id: 1548
github_issue_url: https://github.com/alsotoes/momo/issues/1548
github_issue_title: "ci(security): add GitHub CodeQL advisory analysis"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [security, automation, ci, severity:medium]
github_pr_id: 1549
---
# Change: GitHub CodeQL Advisory Analysis

**PR:** https://github.com/alsotoes/momo/pull/1549

**Related Issues:** https://github.com/alsotoes/momo/issues/1548

## Why

SonarCloud, golangci-lint, and Pentest were the only static signals; CodeQL
adds an independent Go dataflow/taint SAST signal.

## What Changes

- Add `.github/workflows/codeql.yml` on push `master`, PR `master`, weekly
  schedule, workflow_dispatch; permissions contents/actions read +
  security-events write; concurrency and 45m timeout.
- Go 1.26.x; CodeQL actions v4 with `languages: go`, `build-mode: manual`,
  `queries: security-extended`; explicit build over all `go.work` modules;
  advisory first (not a required branch gate).
- Documented in `docs/CORE/STANDARDS.md`; dependency CVE scanning remains
  Dependabot.
