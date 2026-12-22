---
github_issue_id: 1486
github_issue_url: https://github.com/alsotoes/momo/issues/1486
github_issue_title: "docs(governance): align contributor/fork PR rules with steering rules"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, triage]
github_pr_id:
---
# Change: Contributor and Fork PR Rule Synchronization

**PR:** https://github.com/alsotoes/momo/pull/1487

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1486 (business brief)
- https://github.com/alsotoes/momo/issues/1399 (precedent: superpowers skill policy)
- https://github.com/alsotoes/momo/issues/908 (precedent: Rule 73 spec-first)

## Why

PR #1485 (fork contributor fix for volume needle uint32 overflow) showed that
the steering rules and contribution guide disagree on what every PR requires.
The steering rules require a tracking issue + `Resolves #N`, bug PR labels and
assignee, and PR body sections; the contribution guide only mentions issue
linkage for specs and fork CI handling. Gemini is skipped on fork PRs, so
auto-trace never created an issue; Rules 13/55 still demand Gemini approval
while the fork section uses manual maintainer review.

## What Changes

- Amend steering rules in `openspec/config.yaml`: Rules 11, 13, 20, 51, 52,
  54, 55, 70, and 73 explicitly cover every PR, trivial bug fixes, and
  external/fork PRs; fork merge gate uses fork-safe checks plus manual
  maintainer approval instead of Gemini.
- Update `docs/GUIDES/CONTRIBUTING.md` with a short progressive-disclosure PR
  checklist and complete fork PR requirements (issue/link, labels/assignee,
  PR body, tests, docs).
- Add `.github/pull_request_template.md` with the Rule 54 fields.
- Update `docs/AI_FLYING_SOLO.md` reference lines for the fork wording.
- Add ADR with no-blog justification (governance/process change).
- Rule 70 review: fork PRs do not receive repository secrets, so the
  secret-backed reviewer cannot create issues or run enforcement; no
  `ai_reviewer.py` behavior change is possible. Maintainers enforce the rules
  manually, and this rationale is documented here and in the PR.
