# Tunable Read Quorum and Critical-Read Consistency

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1443

Make read consistency an explicit, bounded policy for metadata resolution and
blob reads while preserving default any-replica behavior and POSIX error
mapping.

## ADDED Requirements

### Requirement: Configurable read quorum policy

`[consistency] read_quorum` SHALL accept `any` (default), `quorum`, or `all`;
other values fail config load with `EINVAL`.

#### Scenario: Default policy

**Given** no `[consistency]` section
**When** config loads
**Then** read_quorum is `any`

#### Scenario: Invalid policy refused

**Given** `read_quorum=sometimes`
**When** config loads
**Then** loading fails with `EINVAL`

### Requirement: Metadata read quorum

`MetadataRPCProvider.ResolveMetadata` SHALL count local and remote responses
(including not-found replies) and require 1 for `any`, strict majority for
`quorum`, or all replicas for `all`. Shortfall SHALL return `EIO`; vector-clock
ordering, repair, and delete handling remain unchanged.

#### Scenario: Quorum shortfall fails

**Given** `read_quorum=quorum` and only one of three replicas answers
**When** metadata resolves
**Then** the call fails with `EIO` and read quorum not met

#### Scenario: All replicas answer

**Given** `read_quorum=all` and every replica answers
**When** metadata resolves
**Then** the newest record wins and stale replicas are repaired

### Requirement: Blob read quorum

`CASStore.openVerifiedBlob` SHALL enforce the configured policy using local
presence plus verified survivor Fetch streams whose bytes re-hash to the
content hash. Shortfall or stale bytes SHALL return `EIO`.

#### Scenario: Quorum with one verified survivor succeeds

**Given** local copy present, three participants, and one verified survivor
**When** read_quorum=quorum
**Then** the read succeeds

#### Scenario: All with stale survivor fails

**Given** read_quorum=all and one survivor returns stale bytes
**When** the blob opens
**Then** it fails with `EIO`

#### Scenario: Default any unchanged

**Given** read_quorum=any
**When** a blob opens
**Then** no survivor verification is performed

### Requirement: Error mapping and telemetry

Quorum failures SHALL surface as POSIX `EIO` (mapped by S3/native error
layers) and be auditable via existing error logs/metrics; default behavior and
latency remain unchanged.

#### Scenario: Failure is explicit

**Given** a quorum shortfall
**When** the caller reads the object
**Then** the returned error wraps `EIO`
