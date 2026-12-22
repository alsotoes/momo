---
github_issue_id: 1644
github_issue_url: https://github.com/alsotoes/momo/issues/1644
github_issue_title: "fix(lint): resolve 10 SonarCloud mechanical issues (S3776/S1192/S8209)"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low]
github_pr_id: 1645
---
# Change: Resolve 10 SonarCloud Mechanical Issues

**PR:** https://github.com/alsotoes/momo/pull/1645

**Related Issues:** https://github.com/alsotoes/momo/issues/1644

## Why

SonarCloud reports 54 open issues; this batch resolves 10 low-risk mechanical
findings (cognitive complexity, duplicated literals, parameter grouping)
without behavior or API changes.

## What Changes

- Split filesystem error mapping, AWS header-line error helpers, SigV4 character
  validation, and raw backend setup helpers to reduce cognitive complexity.
- Introduce S3 constants for repeated literals and reuse existing
  `writeXMLResponse` helper to remove new-code duplication.
- Group consecutive same-type parameters on storage `Put`.
- Add unit tests covering the extracted error helpers and setup branches.
