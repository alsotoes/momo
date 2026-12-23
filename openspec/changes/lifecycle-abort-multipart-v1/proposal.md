---
github_issue_id: 1639
github_issue_url: https://github.com/alsotoes/momo/issues/1639
github_issue_title: "feat(s3): support lifecycle AbortIncompleteMultipartUpload rule"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, testing, severity:low, design]
github_pr_id: 1680
---
# Change: Honour Lifecycle AbortIncompleteMultipartUpload Rules

**PR:** https://github.com/alsotoes/momo/pull/1680

**Related Issues:** https://github.com/alsotoes/momo/issues/1639

## Why

S3 clients express stale multipart cleanup per bucket with the lifecycle
`AbortIncompleteMultipartUpload` rule. Momo only had the daemon-wide
`[storage] multipart_upload_ttl`, and its lifecycle parser rejected a rule that
carried only this action.

## What Changes

- `LifecycleRule.AbortIncompleteDays` (JSON `abort_incomplete_days`);
  `LifecycleConfig.AbortIncompleteDaysFor(key)` returns the first Enabled rule
  with an abort action whose prefix matches.
- XML parse/format of `<AbortIncompleteMultipartUpload><DaysAfterInitiation>N</DaysAfterInitiation></AbortIncompleteMultipartUpload>`;
  `N <= 0` fails `EINVAL`; a rule with only this action is accepted.
- Multipart reaper: package-level `SetMultipartLifecycleResolver` hook; a
  matching rule's deadline applies when stricter than the global
  `multipart_upload_ttl` (the stricter deadline always wins; global `0` still
  disables reaping). Daemon wires the resolver from the CASStore's bucket
  lifecycle configs.
- Tests: XML parse/format/validation; reaper matching-prefix earlier expiry,
  disabled/non-matching ignored, longer rule never extends the global TTL;
  server resolver lookup.

## Non-Goals

- No change to `multipart_upload_ttl` semantics; no per-session persistence
  change; versioned buckets need no marker (a multipart session is not an
  object).
