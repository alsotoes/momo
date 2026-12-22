# Transport Complexity Cleanup

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1648

Reduce cognitive complexity and duplicated literals in the transport package.

## ADDED Requirements

### Requirement: Transport behavior remains unchanged

The refactor SHALL split transport helpers and replace repeated S3 strings
with constants while preserving wire responses, syscall error mappings,
deadlines, recovery and logging behaviour.

#### Scenario: Existing transport suite passes

**Given** the transport and server test suites
**When** the transport helpers are extracted and literals shared
**Then** all tests pass, `make lint` reports zero issues, and Sonar's new-code
coverage and duplication gates pass.
