# Verified Metadata Shard Split Completion

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1519

Verify an in-progress metadata shard split before commit and allow opt-in
verified auto-completion.

## ADDED Requirements

### Requirement: Split verification

`VerifySplit` SHALL fail with `ENOTSUP` without an active split and `EINVAL`
for invalid pending count/nodes; on success it SHALL sample bounded migration
unions (64 keys) and verify non-empty replicas. `CompleteIfVerified` SHALL commit
only when verification passes.

#### Scenario: Verify and complete

**Given** a migrating ring
**When** VerifySplit then CompleteIfVerified run
**Then** verification succeeds and split commits

#### Scenario: Verify without migration

**Given** a non-migrating ring
**When** CompleteIfVerified runs
**Then** it fails ENOTSUP and state is unchanged

### Requirement: Opt-in auto-complete

`MetadataRPCProvider.AutoCompleteSplit` SHALL do nothing unless
`metadata_shard_split_auto_complete` is enabled (default false) and a split is
migrating; `MigrationStatus` SHALL report state and verification error.

#### Scenario: Auto-complete disabled

**Given** default policy
**When** AutoCompleteSplit runs
**Then** it returns false with nil error

#### Scenario: Auto-complete enabled

**Given** verification policy AutoComplete=true and migrating ring
**When** AutoCompleteSplit runs
**Then** the verified split commits
