# Superpowers Skill Invocation Policy

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1399

## Purpose

Make skill use consistent across agents without letting plugin instructions
from [`obra/superpowers`](https://github.com/obra/superpowers) override the
repository's own process.

## Requirements

### Requirement: Project Rules Take Precedence

When a skill instruction conflicts with `openspec/config.yaml`, `AGENTS.md`, or
`docs/CORE/STANDARDS.md`, the repository rule wins.

#### Scenario: Conflicting instructions
**Given** a skill asks for an artifact the repository does not use
**When** an agent follows the skill
**Then** it skips that artifact and follows the repository rule

### Requirement: Skills Map To Phases

Skills are invoked by phase: `systematic-debugging` for bugs and failing tests,
`test-driven-development` for new non-trivial logic, `brainstorming` only to feed
an OpenSpec proposal, and the OpenSpec `tasks.md` instead of duplicate planning
skills.

#### Scenario: Bug fix
**Given** a failing test or a reported crash
**When** an agent starts the work
**Then** it applies `systematic-debugging` before proposing a fix

### Requirement: No Gate Bypass

No skill may skip tests, `make lint`, the complexity budget, ADR/blog sync, or
issue-spec traceability.

#### Scenario: Skill suggests a shortcut
**Given** a skill tells an agent to ship without a test or lint run
**When** the agent applies the policy
**Then** the repository gates still run and block the change if they fail
