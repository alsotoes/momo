---
github_issue_id: 1497
github_issue_url: https://github.com/alsotoes/momo/issues/1497
github_issue_title: "docs(governance): codify issue research notes and triage clearance before implementation"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation]
github_pr_id:
---
# Change: Issue Research Notes and Triage Clearance

**PR:** https://github.com/alsotoes/momo/pull/1498

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1497 (tracking)

## Why

Autonomous work on triaged issues (#1446) showed a missing workflow step: the
issue carried a `triage` label, and the agent moved straight to implementation
without first recording code/doc research, constraints, chosen approach, and
planned tests/docs on the issue. The research was done inline and only later
posted to the issue body; the `triage` label was left on an in-flight issue.

Rule 72 covers ownership and category/automation labels, but neither the
steering rules nor the AI Flying Solo workflow say how `triage` is cleared and
what research must precede implementation.

## What Changes

- `openspec/config.yaml`: add Rule 98 — Issue Research Notes and Triage
  Clearance (research first, record notes on the issue, remove `triage`, then
  create the branch and implement).
- `docs/AI_FLYING_SOLO.md`: reference Rule 98; add Step 0b with the exact
  checklist and commands; update Step 0 pointer, pitfalls, and flow diagram.
- OpenSpec change (this one), ADR via `make adr-sync`, and a no-blog
  justification (governance-only change).

## Non-Goals

- No change to `ai_reviewer.py` or PR review gates: triage clearance happens
  before branch/PR creation, and PR review behavior is unchanged.
- No application code change.

## Impact

Governance/workflow only. Triaged issues get documented research notes before
implementation, and `triage` is removed once research is recorded.
