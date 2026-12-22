---
github_issue_id: 1453
github_issue_url: https://github.com/alsotoes/momo/issues/1453
github_issue_title: "feat(storage): add access-driven adaptive tiering and node capability tags"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium, design]
github_pr_id:
---
# Change: Capability-Tag Tier Placement

**PR:** https://github.com/alsotoes/momo/pull/1533

**Related Issues:** https://github.com/alsotoes/momo/issues/1453

## Why

Tiering needs explicit node capability tags and a safe placement policy before
physical migration.

## What Changes

- `[daemon.N] tier` (hot/warm/cold, invalid EINVAL) carried to `Node.Tier` and
  placement fingerprint; `[tiering] enabled` + `preferred_tier` (required when
  enabled; validated); `ClusterMap.TieringEnabled/PreferredTier`.
- Placement prefers eligible nodes matching preferred tier when any exist and
  falls back to all eligible nodes if no node matches (unavailable-tier safety);
  default disabled unchanged.
- Tests tag/filter/fallback/fingerprint; default no-op; docs/OpenSpec/ADR
  no-blog. Physical blob migration/QoS occupancy remains follow-up phase.

## Non-Goals

- No physical blob migration between backends, no tier migration goroutine,
  no durability weakening.
