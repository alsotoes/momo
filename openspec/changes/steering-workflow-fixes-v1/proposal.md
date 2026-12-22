# Change: Steering Rules and AI Flying Solo Workflow Fixes v1

**PR:** https://github.com/alsotoes/momo/pull/1492

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1491 (tracking)

## Why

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

## What Changes

- `openspec/config.yaml`: amend Rules 55, 71, 73, 76, 86; add Rules 96
  (transient infra flake triage) and 97 (agent issue-creation idempotency).
- `.github/scripts/ai_reviewer.py`: emit a docs-only approval
  (`✅ Docs-only change — no code diff to review.`) when the PR changes only
  files under `docs/` and traceability is satisfied; add `is_docs_only_change`
  helper and unit tests.
- `docs/AI_FLYING_SOLO.md`: update pre-flight (master run SHA filter, projectmem
  dirty-tree note, duplicate issue guard), Step 11/14 docs-only merge path,
  flake triage step, Rule 82 -> Rule 83 references, and context tools note.
- `docs/blog/WRITING_GUIDE.md`: document bidirectional `related` links.

## Non-Goals

- No application/Go code changes.
- No new blog post: governance-only change (no-blog justification recorded).

## Impact

- Governance + reviewer script only. `Resolves #1491`.
