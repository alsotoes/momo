# Sonar Duplicated-Literal Cleanup

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1646

Resolve ten duplicated-string-literal findings without changing behavior.

## ADDED Requirements

### Requirement: Shared constants for repeated strings

The change SHALL replace repeated S3 gateway and crypto streaming literals with
shared constants while preserving all wire headers, error messages, and format
strings exactly.

#### Scenario: Wire behavior remains identical

**Given** the existing transport, crypto, server, and client test suites
**When** the ten duplicated literals are replaced with constants
**Then** all tests pass, `make lint` reports zero issues, and Sonar's new-code
coverage and duplication gates pass.
