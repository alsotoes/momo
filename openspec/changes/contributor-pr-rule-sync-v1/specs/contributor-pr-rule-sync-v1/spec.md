# Contributor and Fork PR Rule Synchronization

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1486

Make steering rules and contribution guidance agree for every PR, including
trivial bug fixes and external/fork contributions.

## ADDED Requirements

### Requirement: Every PR Needs a Tracking Issue and Resolves Link

Rules 11 and 73 SHALL state that every PR, including trivial bug fixes and
external/fork PRs, needs a tracking issue and `Resolves #N`; when the reviewer
is skipped on a fork, the maintainer ensures the issue/link before merge.

#### Scenario: Fork bug fix without issue
**Given** a fork PR fixing a bug and no tracking issue
**When** a maintainer reviews it
**Then** the guide and rules require creating/reusing an issue and adding `Resolves #N` before merge

### Requirement: Fork PR Merge Gate Matches Manual Review

Rules 13 and 55 SHALL define the fork exception: secret-backed Gemini review is
skipped, all fork-safe checks must pass, a maintainer manually approves, the
three-dot diff check still applies, and auto-merge is not used.

#### Scenario: Fork PR with green fork-safe checks
**Given** a fork PR with all fork-safe checks green and a manual maintainer approval
**When** merge readiness is evaluated
**Then** it satisfies the fork merge gate without a Gemini approval

### Requirement: Bug PR Labels, Assignee, and Body Apply to Fork PRs

Rules 51, 52, and 54 SHALL apply to every PR including fork PRs; maintainers add
the `bug` label/assignee and complete missing PR body sections before merge.

#### Scenario: External contributor cannot set labels
**Given** a fork bug-fix PR with no labels or assignee
**When** the maintainer prepares it for merge
**Then** the maintainer applies the labels/assignee and completes the PR body

### Requirement: Progressive Disclosure PR Checklist

`docs/GUIDES/CONTRIBUTING.md` SHALL show a short PR checklist at the top and
link to the steering rules for details, including tests, docs sync, OpenSpec /
ADR / blog scope, and fork review rules.

#### Scenario: New contributor opens the guide
**Given** a contributor reading the guide top to bottom
**When** they scan the PR checklist
**Then** they see issue/link, body, tests, docs, labels, and fork rules with links to detail

### Requirement: Rule 70 Fork Rationale

The change SHALL document why no reviewer script change applies for skipped fork
reviews; maintainers enforce issue, labels, body, tests and docs manually.

#### Scenario: Fork PR review path
**Given** a fork PR where the secret-backed Gemini reviewer is skipped
**When** maintainers apply the fork merge gate
**Then** they verify issue link, labels/assignee, PR body sections, tests and docs manually before merge
