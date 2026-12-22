# Sonar Mechanical Cleanup

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1644

Resolve ten mechanical SonarCloud findings without changing behavior.

## ADDED Requirements

### Requirement: Zero-behavior Sonar cleanup

The change SHALL reduce cognitive complexity, replace duplicated S3 literals
with constants, and group same-type parameters while preserving existing
behavior, error contracts, and public API signatures.

#### Scenario: Existing behavior is preserved

**Given** a running test suite against the changed storage and transport code
**When** the ten Sonar findings are fixed
**Then** all existing tests pass, `make lint` reports zero issues, and Sonar's
new-code coverage and duplication gates pass.
