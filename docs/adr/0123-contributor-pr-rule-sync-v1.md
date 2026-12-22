# 0123-contributor-pr-rule-sync-v1

## Status
Accepted

## Confidence
High

## Context
PR #1485 (fork contributor fix for volume needle uint32 overflow) showed that
the steering rules and contribution guide disagree on what every PR requires.
The steering rules require a tracking issue + `Resolves #N`, bug PR labels and
assignee, and PR body sections; the contribution guide only mentions issue
linkage for specs and fork CI handling. Gemini is skipped on fork PRs, so
auto-trace never created an issue; Rules 13/55 still demand Gemini approval
while the fork section uses manual maintainer review.

## Decision
- Every PR Needs a Tracking Issue and Resolves Link: Rules 11 and 73 SHALL state that every PR, including trivial bug fixes and external/fork PRs, needs a tracking issue and `Resolves #N`; when the reviewer is skipped on a fork, the maintainer ensures the issue/link before merge.
- Fork PR Merge Gate Matches Manual Review: Rules 13 and 55 SHALL define the fork exception: secret-backed Gemini review is skipped, all fork-safe checks must pass, a maintainer manually approves, the three-dot diff check still applies, and auto-merge is not used.
- Bug PR Labels, Assignee, and Body Apply to Fork PRs: Rules 51, 52, and 54 SHALL apply to every PR including fork PRs; maintainers add the `bug` label/assignee and complete missing PR body sections before merge.
- Progressive Disclosure PR Checklist: `docs/GUIDES/CONTRIBUTING.md` SHALL show a short PR checklist at the top and link to the steering rules for details, including tests, docs sync, OpenSpec / ADR / blog scope, and fork review rules.
- Rule 70 Fork Rationale: The change SHALL document why no reviewer script change applies for skipped fork reviews; maintainers enforce issue, labels, body, tests and docs manually.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1486
- PR: #1487
- Spec: `openspec/changes/contributor-pr-rule-sync-v1/`
- Blog: 

