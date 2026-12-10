# Change: Superpowers Skill Invocation Policy

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1399

## Why

The `superpowers` opencode plugin (https://github.com/obra/superpowers) is installed globally and injects its
`using-superpowers` instruction into every session, but the repository has no
policy for when its skills apply. Agents either skip them or run ceremony that
duplicates the project's OpenSpec, TDD, review, and branch flow.

## What Changes

Add one steering rule that maps each skill to a phase and states that project
rules always win. No code, protocol, or runtime behavior changes.

## Non-Goals

- No change to the plugin, its pin, or its installation.
- No new mandatory ceremony: skills feed the existing gates, they do not add
  parallel artifacts.

## References

- Upstream plugin: https://github.com/obra/superpowers
- Issue: https://github.com/alsotoes/momo/issues/1399
