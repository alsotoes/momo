# Client Cleanup

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1652

Resolve client Sonar findings without changing wire behaviour.

## ADDED Requirements

### Requirement: Client API signatures cleaned

The change SHALL replace long positional argument lists with option structs,
group same-type parameters, and reduce `Connect`/`Download` complexity while
preserving upload and download semantics, error mappings and cache behaviour.

#### Scenario: Client and server suites pass

**Given** the client, server and CLI tests
**When** the option structs and helper refactors are applied
**Then** all tests pass, `make lint` reports zero issues, and Sonar's new-code
gate passes.
