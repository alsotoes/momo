# Spec: Steering Rules and AI Flying Solo Workflow Fixes v1

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1491

## Requirements

### SRWF-A1: Docs-only PRs receive a reviewer approval path

**Requirement:** The AI reviewer MUST approve a PR whose only changes are under
`docs/` once traceability is satisfied, so Rule 55's `✅` merge gate works
without an undocumented exception.

**Scenario: Docs-only PR**

Given a PR whose three-dot diff changes at least one file and every file is
under `docs/`,
And the PR body links a tracking issue (or the reviewer creates one),
When the reviewer runs,
Then it emits `✅ Docs-only change — no code diff to review.`,
And enables the normal CI/Sonar merge gate.

**Scenario: Mixed docs and code changes**

Given a PR changing `docs/` and any non-docs file,
When the reviewer runs,
Then the docs-only path does not apply and the normal diff review runs.

**Scenario: Docs-only PR without a tracking issue**

Given a docs-only PR with no issue link,
When the reviewer cannot create a tracking issue,
Then no docs-only approval is emitted.

### SRWF-A2: Rule 73 exempts docs-only/blog-only PRs

**Requirement:** `openspec/config.yaml` Rule 73 MUST state that docs-only and
blog-only PRs (zero code/spec surface, all files under `docs/`) require a
tracking issue but no OpenSpec change, and blog `artifacts` anchor to an
existing spec/ADR.

### SRWF-A3: Rule 76 documents bidirectional related links

**Requirement:** Rule 76 and `docs/blog/WRITING_GUIDE.md` MUST state that every
`related` entry must exist and link back to the new post, as enforced by
`blog_check.py`.

### SRWF-A4: Rule 71 checks all master runs for the latest SHA

**Requirement:** Rule 71 and the AIFS pre-flight MUST instruct the agent to
filter master workflow runs by the current master SHA (`--limit 30`), not
`--limit 5`.

### SRWF-A5: Transient infrastructure flake triage

**Requirement:** Rule 96 MUST require one rerun of a failed job for non-code
infra flakes (setup hang, ephemeral-port race, sub-µs bench noise), then either
record the flake issue / allowlist entry or treat persistent failure as real
per Rule 64.

### SRWF-A6: Agent issue-creation idempotency

**Requirement:** Rule 97 MUST require verifying whether `gh issue create`
already succeeded before retrying on error, preventing duplicate issues.

### SRWF-A7: Doc-only PR commits exclude benchmark hook noise

**Requirement:** Rule 86 MUST state doc-only PR commits use explicit paths and
`--no-verify`, excluding hook-regenerated benchmark files.

### SRWF-A8: AIFS references, pre-flight, and duplicate guard corrected

**Requirement:** `docs/AI_FLYING_SOLO.md` MUST fix Rule 82 -> Rule 83 flake
references, document the projectmem dirty-tree exception, add a duplicate
issue creation guard in Step 1, and note context tools (projectmem/codegraph).

## Non-Goals

- No change to Rule 83 allowlist contents.
- No application code change.
