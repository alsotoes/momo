---
github_issue_id: 1520
github_issue_url: https://github.com/alsotoes/momo/issues/1520
github_issue_title: "feat(placement): add placement epoch fetch and union-read migration guard"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, design]
github_pr_id:
---
# Change: Placement Epoch Guard and Payload

**PR:** https://github.com/alsotoes/momo/pull/1524

**Related Issues:** https://github.com/alsotoes/momo/issues/1520, https://github.com/alsotoes/momo/issues/1438

## Why

#1438 detected fingerprint mismatch but carried no configuration epoch; rolling
changes need epoch-aware detection while keeping reads available.

## What Changes

- `p2p.PlacementInfo{Fingerprint,Epoch}` wire `fingerprint|epoch` bounded 128;
  legacy fingerprint-only decodes epoch 0; malformed formats return `EBADMSG`.
- `[global] placement_epoch` uint64 default 0; daemon advertises/observes
  `(fingerprint, epoch)` over `MsgPlacement`; mismatch or differing epoch logs
  audit, sets metrics/health mismatch and refuses new writes; reads remain
  available; fail-closed without automatic peer config apply.
- Tests: wire legacy/epoch/malformed, daemon observer epoch mismatch; docs/
  OpenSpec/ADR no-blog.

## Non-Goals

- No automatic peer config fetch/apply/consensus or union-read mutation; no
  background goroutine; apply remains operator-driven (no SPOF).
