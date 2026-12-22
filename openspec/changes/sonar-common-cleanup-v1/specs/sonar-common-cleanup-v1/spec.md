# Common Cleanup

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1654

Resolve common-package Sonar findings without behavior changes.

## ADDED Requirements

### Requirement: Config and placement behavior preserved

The change SHALL extract config-loading and CRUSH placement helpers while
preserving configuration defaults, validation errors, and deterministic
placement ordering.

#### Scenario: Common suite passes

**Given** the common tests
**When** the helpers are extracted
**Then** all common tests pass, `make lint` reports zero issues, and Sonar's
new-code gate passes.
