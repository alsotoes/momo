# 0146-steering-workflow-fixes-v1

## Status
Accepted

## Confidence
High

## Context
Recent autonomous work surfaced gaps between the steering rules, the AI Flying
Solo workflow, and the reviewer script:

1. The AI reviewer filters `docs/*` out of its diff, so a docs-only PR always
   returns "No relevant changes to review." and can never satisfy Rule 55's
   reviewer `✅` gate. Docs-only PRs (#1487, #1490) merged only through an
   undocumented exception.
2. Rule 73 requires an OpenSpec change for enhancement PRs with no exemption
   for docs-only/blog-only work.
3. Rule 76 requires `related` blog links but never states `blog_check.py`
   enforces them bidirectionally; the first submission of post 097 failed on
   one-way links.
4. Rule 71 and the AIFS pre-flight check `gh run list --branch master --limit 5`,
   which can miss runs because master has more than five workflows.
5. The workflow has no generic transient-infrastructure flake rule. Observed
   flakes: the Pentest "Set up Perl" step hanging until the 30-minute job
   timeout, `freeAddr` TOCTOU `bind: address already in use`, and sub-microsecond
   benchmark noise outside the Rule 83 allowlist (`DeriveKey-4`,
   `CrushOptimized-4`).
6. Retrying `gh issue create` after a command error created duplicate tracking
   issues (#862/#863/#864). Rules 20/90 cover reviewer-created duplicates only.
7. Doc-only PR commits trigger the pre-commit benchmark hook, which stages
   `.github/data/benchmark_history.csv` and a stale `docs/PERFORMANCE.md` path;
   precedent commits (#1482) had to strip that noise.
8. `docs/AI_FLYING_SOLO.md` cites "Rule 82" for the benchmark flake allowlist
   while the rule in `openspec/config.yaml` is Rule 83; projectmem also
   auto-modifies tracked `.projectmem/summary.md`, which trips the clean-tree
   pre-flight check.

## Decision


## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1491
- PR: #1492
- Spec: `openspec/changes/steering-workflow-fixes-v1/`
- Blog: 

