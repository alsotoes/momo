# Detailed Health Handler Cleanup

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1664

Reduce detailed health handler complexity without changing its JSON output.

## ADDED Requirements

### Requirement: Detailed health response preserved

The change SHALL extract health helpers while preserving all JSON fields,
omitted blocks, defaults, provider calls and log messages.

#### Scenario: Server suite passes

**Given** the server tests
**When** the helpers are extracted
**Then** all server tests pass, `make lint` reports zero issues and Sonar's
new-code gate passes.
