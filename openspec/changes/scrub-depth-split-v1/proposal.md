---
github_issue_id: 1440
github_issue_url: https://github.com/alsotoes/momo/issues/1440
github_issue_title: "feat(scrub): add shallow/deep scrub split and replica/metadata anti-entropy"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:high, design]
github_pr_id:
---
# Change: Shallow/Deep Scrub Split

**PR:** https://github.com/alsotoes/momo/pull/1531

**Related Issues:** https://github.com/alsotoes/momo/issues/1440

## Why

Full hash scrub is expensive; operators need a fast shallow existence pass and
preserve deep hash verification.

## What Changes

- `[storage] scrub_depth` (`deep` default preserving existing hash verify;
  `shallow` verifies blob open/existence only; invalid `EINVAL`);
  `ScrubConfig.Depth`/`CASStore.SetScrubDepth`; scrubBlob shallow closes handle
  without hashing; deep unchanged; missing blob treated as tolerated via
  `errors.Is`/`os.IsNotExist`.
- Tests shallow/deep/missing/validation; docs/OpenSpec/ADR no-blog. Replica and
  metadata anti-entropy RPC remains follow-up integration.

## Non-Goals

- No new scrub RPC/anti-entropy protocol in this increment, no default change
  (deep), no new dependency.
