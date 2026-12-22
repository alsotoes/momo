# Momo CLI and Stream Footer Cleanup

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1656

Resolve the remaining small Sonar findings without behavior changes.

## ADDED Requirements

### Requirement: CLI and stream footer behavior preserved

The change SHALL group stream footer buffers and split the CLI entry point into
handlers while preserving all flags, exit codes, log strings and streaming
ciphertext bytes.

#### Scenario: Crypto and CLI tests pass

**Given** the crypto and CLI tests
**When** the handlers and footer struct are applied
**Then** all tests pass, `make lint` reports zero issues and Sonar's new-code
gate passes.
