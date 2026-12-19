# Dynamic Metadata Shard Splitting

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1452

Add a bounded versioned shard split protocol to the metadata ring while
preserving default 256-shard behavior and quorum safety.

## ADDED Requirements

### Requirement: Versioned split lifecycle

`Ring.BeginSplit` SHALL double shard count up to a cap, increment version, and
enter migrating state with pending shards; dry-run SHALL not mutate; a second
begin while migrating SHALL fail `EBUSY`; `CompleteSplit` SHALL atomically commit
pending shards; `AbortSplit` SHALL restore the previous ring; empty rings SHALL
refuse split.

#### Scenario: Dry run then commit

**Given** a 5-node ring at version 1
**When** BeginSplit(dryRun) then BeginSplit(false) then CompleteSplit
**Then** dry-run does not mutate, migration starts, and commit uses doubled
shards with a new version

#### Scenario: Abort restores old mapping

**Given** a migrating ring
**When** AbortSplit runs
**Then** replicas are identical to pre-split mapping

### Requirement: Quorum-safe migration routing

During migration `MigrationReplicas(key,M)` SHALL return the deduped union of
old and pending replica sets; metadata provider reads/writes/deletes SHALL use
that union while migrating so both sides converge without losing records.

#### Scenario: Union includes old and new replicas

**Given** a migrating ring
**When** MigrationReplicas runs for a key
**Then** every old and new replica appears in the bounded union

### Requirement: Trigger policy and compatibility

`MaybeSplit` SHALL trigger only when object count reaches threshold (0
disabled), not already migrating, and within max cap; dry-run reports plan;
`[momofs] metadata_shard_split_*` config validates (`EINVAL` invalid bounds);
default 256-shard deployments unchanged.

#### Scenario: Below threshold no split

**Given** threshold 100 and 50 objects
**When** MaybeSplit runs
**Then** no split triggers

#### Scenario: Cap enforced

**Given** max shards equals current count
**When** BeginSplit runs
**Then** split fails `EINVAL`
