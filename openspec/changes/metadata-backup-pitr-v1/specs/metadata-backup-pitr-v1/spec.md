# Scheduled Metadata Snapshots, PITR, and Restore Verification

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1457

Provide scheduled, bounded, verifiable metadata snapshots and a tested restore path without weakening existing metadata durability.

## ADDED Requirements

### Requirement: Configurable Snapshot Schedule

The daemon SHALL support explicit metadata snapshot interval and retention settings; absent settings MUST preserve current behavior (no automatic snapshots).

#### Scenario: Default disabled
**Given** no snapshot configuration
**When** the daemon starts and runs
**Then** no scheduled snapshot goroutine runs and behavior matches today

#### Scenario: Scheduled snapshot
**Given** `[momofs] metadata_snapshot_interval` is positive and a valid retention is configured
**When** the interval elapses
**Then** the daemon writes a complete snapshot to a temporary path, fsyncs, and atomically renames it into the snapshot directory

### Requirement: Retention and Disk Bounds

Snapshot pruning SHALL keep the configured retention set and SHALL refuse unsafe configurations before starting.

#### Scenario: Retention prune
**Given** retention permits two daily snapshots
**When** a third daily snapshot succeeds
**Then** the oldest snapshot beyond retention is removed atomically

#### Scenario: Invalid configuration
**Given** a non-positive interval or malformed retention
**When** configuration loads
**Then** loading fails with EINVAL

### Requirement: Restore Verification

A restore verification operation SHALL validate the restored database and metadata consistency before it is accepted.

#### Scenario: Valid backup verified
**Given** a snapshot written by a healthy node
**When** verification opens the snapshot read-only and checks required buckets and checksums
**Then** verification succeeds and reports counts

#### Scenario: Corrupt backup rejected
**Given** a truncated or bit-flipped snapshot
**When** verification runs
**Then** it fails with an explicit error and never reports success

### Requirement: Observable Health

Snapshot attempts, failures, last success time, and retained count SHALL be observable without exposing filesystem paths in unauthenticated responses.

#### Scenario: Failed snapshot
**Given** a snapshot write fails
**When** the failure is recorded
**Then** a bounded metric/counter increments and `/health/detailed` reports failure and last-success age, not an absolute path

### Requirement: Snapshot Safety

Snapshots SHALL NOT block foreground metadata writes unboundedly and SHALL recover from crash/restart without exposing a partial file as a snapshot.

#### Scenario: Restart during snapshot
**Given** the process crashes after writing a temporary snapshot but before rename
**When** the daemon restarts
**Then** the temporary file is ignored/cleaned and never offered as a valid snapshot
