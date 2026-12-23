---
github_issue_id: 1674
github_issue_url: https://github.com/alsotoes/momo/issues/1674
github_issue_title: "fix(security): sanitize user-controlled values in logs"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [bug, security, automation, severity:medium]
github_pr_id: 1675
---
# Change: Sanitize User-Controlled Values in Logs

**PR:** https://github.com/alsotoes/momo/pull/1675

**Related Issues:** https://github.com/alsotoes/momo/issues/1674

## Why

CodeQL reports 32 `go/log-injection` medium alerts across 15 files. Values such
as object keys, paths, remote addresses, bucket names and errors reach
`log.Printf` without a CodeQL-recognized sanitizer barrier; the previous
`SanitizeLog` fast path and custom byte loop were not recognized.

## What Changes

- Make `common.SanitizeLog` normalize `\n` and `\r` via `strings.ReplaceAll`
  before stripping remaining control characters, preserving existing output.
- Wrap every flagged user-derived value and error with `common.SanitizeLog`.
- Keep existing CR/LF/NUL/ANSI sanitization tests passing.
