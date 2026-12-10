# 0116-superpowers-skill-policy

## Status
Accepted

## Confidence
High

## Context
The [`superpowers`](https://github.com/obra/superpowers) opencode plugin is installed globally and injects its
`using-superpowers` instruction into every session, but the repository has no
policy for when its skills apply. Agents either skip them or run ceremony that
duplicates the project's OpenSpec, TDD, review, and branch flow.

## Decision
- Project Rules Take Precedence: When a skill instruction conflicts with `openspec/config.yaml`, `AGENTS.md`, or `docs/CORE/STANDARDS.md`, the repository rule wins.
- Skills Map To Phases: Skills are invoked by phase: `systematic-debugging` for bugs and failing tests, `test-driven-development` for new non-trivial logic, `brainstorming` only to feed an OpenSpec proposal, and the OpenSpec `tasks.md` instead of duplicate planning skills.
- No Gate Bypass: No skill may skip tests, `make lint`, the complexity budget, ADR/blog sync, or issue-spec traceability.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1399
- PR: 
- Spec: `openspec/changes/superpowers-skill-policy/`
- Blog: 

