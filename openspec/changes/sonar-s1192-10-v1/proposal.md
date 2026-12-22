---
github_issue_id: 1646
github_issue_url: https://github.com/alsotoes/momo/issues/1646
github_issue_title: "fix(lint): resolve 10 SonarCloud S1192 duplicated-literal issues"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low]
github_pr_id: 1647
---
# Change: Resolve 10 SonarCloud Duplicated-Literal Issues

**PR:** https://github.com/alsotoes/momo/pull/1647

**Related Issues:** https://github.com/alsotoes/momo/issues/1646

## Why

SonarCloud reports 45 open issues; this batch resolves 10 `go:S1192`
duplicated-literal findings in the S3 gateway and crypto streaming codec
without behavior changes.

## What Changes

- Add constants for repeated S3 literals: insufficient-storage message,
  checksum algorithm key, loopback host, request prefixes, connection-close
  suffixes, `Content-Encoding`, and `content-type`.
- Add a shared `errInvalidChunkSize` format constant in crypto streaming.
- Add focused tests covering malformed chunk sizes and the S3 storage-full
  error response.
