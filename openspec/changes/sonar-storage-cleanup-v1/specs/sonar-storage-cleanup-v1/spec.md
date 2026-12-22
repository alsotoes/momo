# Storage Cleanup

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1650

Resolve storage Sonar findings without changing behavior.

## ADDED Requirements

### Requirement: Storage behavior preserved

The change SHALL remove the context field and reduce cognitive complexity of
tombstone application and listing while preserving lock, transaction, recovery,
pin and error semantics.

#### Scenario: Storage suite passes

**Given** the storage tests
**When** the helpers are extracted and ctxReader reworked
**Then** all storage tests pass and Sonar's new-code gate passes.
