# Server Parameter Cleanup

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1658

Resolve server parameter grouping and rebalance complexity without behavior changes.

## ADDED Requirements

### Requirement: Rebalance behavior preserved

The change SHALL group parameters and split rebalance helpers while preserving
disk watermarks, access-heat ordering, count guard and push/drop semantics.

#### Scenario: Server suite passes

**Given** the server tests
**When** the signatures and rebalance helpers change
**Then** all server tests pass, `make lint` reports zero issues and Sonar's
new-code gate passes.
