---
github_issue_id: 1648
github_issue_url: https://github.com/alsotoes/momo/issues/1648
github_issue_title: "fix(lint): reduce cognitive complexity in transport package and dedupe S3 literals"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium]
github_pr_id: 1649
---
# Change: Reduce Transport Cognitive Complexity and Dedupe S3 Literals

**PR:** https://github.com/alsotoes/momo/pull/1649

**Related Issues:** https://github.com/alsotoes/momo/issues/1648

## Why

SonarCloud reports cognitive-complexity and duplicated-literal findings across
the transport package; this change resolves them without changing wire
behaviour, error messages, or deadlines.

## What Changes

- Split `Listen`, native TCP/QUIC handshake parsing, S3 metadata parsing,
  header collection, batch delete, range parsing and ListObjectsV2 XML
  generation into focused helpers.
- Share the duplicated S3 storage-not-ready and internal-error message
  constants across the gateway.
- Add focused branch tests for the new helpers; keep all response bytes and
  error contracts unchanged.
