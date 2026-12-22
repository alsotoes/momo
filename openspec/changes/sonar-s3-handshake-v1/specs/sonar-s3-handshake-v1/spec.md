# S3 Handshake and ListObjectsV2 Cleanup

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1666

Reduce S3 handshake and ListObjectsV2 complexity without changing behavior.

## ADDED Requirements

### Requirement: S3 behavior preserved

The change SHALL extract helper functions while preserving HTTP response bytes,
error mappings, write deadlines, audit logging, routing and ListObjectsV2 XML.

#### Scenario: Transport suite passes

**Given** the transport tests
**When** the helpers are extracted
**Then** all transport tests pass, `make lint` reports zero issues and Sonar's
new-code gate passes.
