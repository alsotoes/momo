---
github_issue_id: 1417
github_issue_url: https://github.com/alsotoes/momo/issues/1417
github_issue_title: "feat(server): configurable homeostasis watermarks and throttle factors"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation]
github_pr_id:
---
# Change: Configurable Homeostasis Watermarks and Throttle Factors

**PR:** https://github.com/alsotoes/momo/pull/1418

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1417 (business brief)
- https://github.com/alsotoes/momo/issues/1403 (umbrella: adaptive systems maturity)

## Why

The admission controller hardcoded its load-shedding policy: above 80% CPU or
memory it halves the connection limit, above 90% it cuts to 25%. Dedicated
storage nodes can run hot without shedding; memory-tight or noisy shared hosts
need to shed earlier. Only the sampling interval was configurable.

## What Changes

- `[server] homeostasis_moderate_water` (default 80)
- `[server] homeostasis_critical_water` (default 90)
- `[server] homeostasis_moderate_limit` (default 50)
- `[server] homeostasis_critical_limit` (default 25)
- Validation enforces ordered watermarks and limits; defaults preserve today's
  behavior exactly.

## Non-Goals

- Changing the promotion/demotion step size or adding hysteresis. This change
  only unfreezes the existing policy; damping can be a separate change.
- Changing the probed connection capacity or the per-connection memory estimate.
