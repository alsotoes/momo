# P2P Metadata Handler Cleanup

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1662

Reduce replication handler complexity without behavior changes.

## ADDED Requirements

### Requirement: Replication handler behavior preserved

The change SHALL extract decoding and reply helpers while preserving field
extraction, rejection and `PutWithMetadata` semantics.

#### Scenario: P2P suite passes

**Given** the p2p tests
**When** the helpers are extracted
**Then** all p2p tests pass, `make lint` reports zero issues and Sonar's new-code
gate passes.
