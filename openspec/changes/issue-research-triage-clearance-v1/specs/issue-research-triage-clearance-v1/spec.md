# Issue Research Notes and Triage Clearance

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1497

Codify the pre-implementation research step on issues: record implementation
research notes on the issue, clear the `triage` label, then create the branch
and implement.

## ADDED Requirements

### Requirement: Rule 98 documents research notes and triage clearance

`openspec/config.yaml` SHALL contain Rule 98 requiring agents to research an
issue, post implementation research notes on the issue, remove the `triage`
label only after the notes are posted, and only then create the branch and
implement.

#### Scenario: Rule 98 exists and is parseable

**Given** the steering rules in `openspec/config.yaml`
**When** the configuration is parsed
**Then** Rule 98 exists and mentions research notes, `triage` label removal,
and the pre-implementation ordering

### Requirement: Research notes are recorded on the issue

Implementation research notes posted on the issue SHALL cover: current behavior
with code/doc pointers, constraints and dependencies, chosen approach with
rejected alternatives, planned tests/docs/ADR/blog artifacts, and the OpenSpec
`Spec:` link once authored.

#### Scenario: Notes precede branch creation

**Given** an issue carrying the `triage` label
**When** an agent starts work
**Then** the issue receives an implementation research notes section or comment
containing the required elements before a branch or implementation commit is
created

### Requirement: Triage label is cleared after research

Once the research notes are posted, the agent SHALL remove the `triage` label
with `gh issue edit <N> --remove-label triage`; category (`enhancement`/`bug`),
`automation`, and severity/design/security labels SHALL remain.

#### Scenario: Triage removed, category retained

**Given** an issue with `enhancement,automation,severity:low,triage`
**When** research notes are posted and clearance runs
**Then** `triage` is removed and the other labels plus assignee remain

### Requirement: AI Flying Solo workflow includes Step 0b

`docs/AI_FLYING_SOLO.md` SHALL reference Rule 98, add Step 0b covering research
notes and triage clearance, point from Step 0 to Step 0b when `triage` is
present, and add a matching pitfall and flow-diagram entry.

#### Scenario: Workflow carries the new step

**Given** the AI Flying Solo workflow document
**When** an agent reads the Issue Ownership Gate
**Then** it is directed to Step 0b and Rule 98 before branch creation

### Requirement: Rule 70 reviewer-script review is documented

Per Rule 70, the change SHALL document that `ai_reviewer.py` needs no update
because triage clearance happens before PR creation and no PR review, labeling,
commenting, or merge behavior changes.

#### Scenario: PR rationale recorded

**Given** the PR for this governance change
**When** the PR body is reviewed
**Then** it explains why no reviewer-script change is needed
