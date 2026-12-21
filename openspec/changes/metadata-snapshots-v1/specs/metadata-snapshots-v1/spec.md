# Scheduled Metadata Snapshots

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1457

Provide whole-store metadata snapshots with verification, restore, and bounded
retention scheduling.

## ADDED Requirements

### Requirement: Snapshot verification and restore

`CreateMetadataSnapshot` SHALL capture all namespace metadata bounded 10000
(`EFBIG`); `VerifyMetadataSnapshot` SHALL check header, item count, non-empty
hashes (`ENOENT`/`EINVAL`); `RestoreMetadataSnapshot` SHALL verify then
reconcile whole namespace metadata to snapshot and return restored count.

#### Scenario: Restore removes newer names

**Given** snapshot with object a then object b added
**When** RestoreMetadataSnapshot runs
**Then** restored=1 and b metadata is absent

#### Scenario: Verify missing

**Given** deleted snapshot id
**When** VerifyMetadataSnapshot runs
**Then** returns ENOENT; empty id returns EINVAL

### Requirement: Bounded scheduler retention

`StartMetadataSnapshots(interval, keep)` SHALL no-op for invalid values, create
snapshots periodically, keep newest `keep` and prune older, and stop on Close;
config keys validate interval>=0 and keep>=1.

#### Scenario: Retention limit

**Given** interval 5ms and keep 2
**When** scheduler ticks
**Then** exactly 2 metadata snapshots remain
