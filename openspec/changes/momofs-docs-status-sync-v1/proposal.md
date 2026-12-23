---
github_issue_id: 1619
github_issue_url: https://github.com/alsotoes/momo/issues/1619
github_issue_title: "docs: sync momofs/COMPARISON roadmap, limitations and recovery status with shipped features"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low]
github_pr_id: 1683
---
# Change: Sync momofs/COMPARISON Docs With Shipped State

**PR:** https://github.com/alsotoes/momo/pull/1683

**Related Issues:** https://github.com/alsotoes/momo/issues/1619

## Why

`docs/momofs/ROADMAP.md`, `LIMITATIONS.md`, `RECOVERY.md`,
`SCRUB_HEALING.md`, `docs/CORE/COMPARISON.md` and `docs/GUIDES/ROADMAP.md`
still list the closed #1426–#1466 wave as open work, claim shipped features
are missing (snapshots, compression, inline, striping, pinning, tiering,
sharding, placement identity), and cite old issue links for remaining gaps.

## What Changes

- Replaced stale statuses with shipped artifacts (issue + PR links) and pointed
  remaining work at the open follow-up issues (#1575–#1643).
- Corrected the Merkle/anti-entropy references (#1440 → #1586; #1440 was the
  scrub-depth split that shipped), erasure coding (codec phase 1 shipped in
  #1427; Mode 4 end-to-end is #1591), and rotation (data-path rotation shipped
  #1445; external KMS providers remain #1595).
- Rebuilt the COMPARISON summary counts and gap tables from the matrix rows
  (59 Have / 3 Partial / 10 Planned / 14 Gap / 8 intentional, 94 total as of
  2026-12-23).

## Non-Goals

- No code change; no re-scoring of the feature matrix beyond reflecting
  shipped state.
