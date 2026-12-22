# 0150-issue-research-triage-clearance-v1

## Status
Accepted

## Confidence
High

## Context
Autonomous work on triaged issues (#1446) showed a missing workflow step: the
issue carried a `triage` label, and the agent moved straight to implementation
without first recording code/doc research, constraints, chosen approach, and
planned tests/docs on the issue. The research was done inline and only later
posted to the issue body; the `triage` label was left on an in-flight issue.

Rule 72 covers ownership and category/automation labels, but neither the
steering rules nor the AI Flying Solo workflow say how `triage` is cleared and
what research must precede implementation.

## Decision
- Rule 98 documents research notes and triage clearance: `openspec/config.yaml` SHALL contain Rule 98 requiring agents to research an issue, post implementation research notes on the issue, remove the `triage` label only after the notes are posted, and only then create the branch and implement.
- Research notes are recorded on the issue: Implementation research notes posted on the issue SHALL cover: current behavior with code/doc pointers, constraints and dependencies, chosen approach with rejected alternatives, planned tests/docs/ADR/blog artifacts, and the OpenSpec `Spec:` link once authored.
- Triage label is cleared after research: Once the research notes are posted, the agent SHALL remove the `triage` label with `gh issue edit <N> --remove-label triage`; category (`enhancement`/`bug`), `automation`, and severity/design/security labels SHALL remain.
- AI Flying Solo workflow includes Step 0b: `docs/AI_FLYING_SOLO.md` SHALL reference Rule 98, add Step 0b covering research notes and triage clearance, point from Step 0 to Step 0b when `triage` is present, and add a matching pitfall and flow-diagram entry.
- Rule 70 reviewer-script review is documented: Per Rule 70, the change SHALL document that `ai_reviewer.py` needs no update because triage clearance happens before PR creation and no PR review, labeling, commenting, or merge behavior changes.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1497
- PR: #1498
- Spec: `openspec/changes/issue-research-triage-clearance-v1/`
- Blog: 

