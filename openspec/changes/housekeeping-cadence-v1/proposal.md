---
github_issue_id: 1423
github_issue_url: https://github.com/alsotoes/momo/issues/1423
github_issue_title: "feat(maintenance): derive housekeeping cadence from retention and TTL"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation]
github_pr_id:
---
# Change: Housekeeping Cadence Follows Retention and TTL

**PR:** https://github.com/alsotoes/momo/pull/1424

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1423 (business brief)
- https://github.com/alsotoes/momo/issues/1403 (umbrella: adaptive systems maturity)

## Why

Two sweeps enforced a policy but ignored its configured window:

- Audit pruning ran every 24 h regardless of `[audit] retention_days`.
- S3 multipart reaping ran every 10 min regardless of `multipart_upload_ttl`.

A one-day audit retention could exceed its window by nearly a day; a one-minute
multipart TTL could leave parts for ten. The interval is the granularity of the
policy, so it should derive from it.

## What Changes

- Audit prune interval = retention/2, clamped to [10 min, 24 h].
- Multipart reap interval = TTL/2, clamped to [1 min, 10 min].
- Defaults (365 days, 24 h) keep today's 24 h and 10 min cadence.
- Adds `docs/REFERENCE/ADAPTIVE_GAPS.md`, the inventory of implemented and
  remaining hardcoded adaptive values.

## Non-Goals

- New configuration keys. This change removes the need for two of them.
- Changing what the sweeps delete, or their startup pass.
