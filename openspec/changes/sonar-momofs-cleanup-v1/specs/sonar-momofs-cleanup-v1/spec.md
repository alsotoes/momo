# MomoFS Cleanup

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1660

Reduce `storeChildren` complexity without behavior changes.

## ADDED Requirements

### Requirement: Store children semantics preserved

The change SHALL extract helpers while preserving prefix filtering, segment
parsing, direct-file priority and synthetic directory entries.

#### Scenario: MomoFS suite passes

**Given** the momofs tests
**When** the helpers are extracted
**Then** all momofs tests pass, `make lint` reports zero issues and Sonar's
new-code gate passes.
