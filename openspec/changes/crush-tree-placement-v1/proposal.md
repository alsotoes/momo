---
github_issue_id: 1454
github_issue_url: https://github.com/alsotoes/momo/issues/1454
github_issue_title: "feat(placement): add opt-in full CRUSH tree placement behind placement fingerprint"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low, design]
github_pr_id:
---
# Change: Opt-In CRUSH Tree Placement

**PR:** https://github.com/alsotoes/momo/pull/1526

**Related Issues:** https://github.com/alsotoes/momo/issues/1454, https://github.com/alsotoes/momo/issues/1438

## Why

CRUSH lite (flat weighted rendezvous) is default; an opt-in tree placement lets
operators test domain-aware tree selection behind a distinct fingerprint without
changing existing clusters.

## What Changes

- `ClusterMap.TreePlacement` + `[global] placement_crush_tree` (default false);
  when enabled Placement selects one node per failure domain ordered by tree
  hash score then fills remaining replicas deterministically; no-domain or
  disabled keeps existing flat behavior.
- PlacementFingerprint includes `crush-tree-v1` vs `wrr-lite-v1` so mismatch
  detection catches algorithm divergence.
- Tests tree deterministic/domain spread/no-domain; docs/OpenSpec/ADR no-blog.
