---
github_issue_id: 1656
github_issue_url: https://github.com/alsotoes/momo/issues/1656
github_issue_title: "fix(lint): reduce momo Run complexity and stream footer parameters"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium]
github_pr_id: 1657
---
# Change: Momo CLI and Stream Footer Cleanup

**PR:** https://github.com/alsotoes/momo/pull/1657

**Related Issues:** https://github.com/alsotoes/momo/issues/1656

## Why

SonarCloud flags `writeStreamFooter` having 8 parameters (`go:S107`) and the
`momo.Run` CLI entry point having cognitive complexity 39 (`go:S3776`).

## What Changes

- Group stream footer buffer slices into `streamFooterBuffers` for the footer
  writer.
- Split `momo.Run` into flag parsing, validation, dispatch and per-command
  handlers while preserving CLI flags, exit codes, log messages and behavior.
