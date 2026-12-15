# Portable Export Archives and Verifiable Tenant Erasure

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1461

Provide portable, verifiable tenant/bucket export and auditable erasure while respecting retention/lock guarantees.

## ADDED Requirements

### Requirement: Verified Portable Export

The system SHALL export a bucket or tenant into a streamable archive containing names, metadata, versions, and content blobs with per-entry checksums; import SHALL verify hashes before committing.

#### Scenario: Export and import round-trip
**Given** a bucket with objects and metadata
**When** it is exported and imported into an empty bucket
**Then** names, metadata, versions, and content hashes match and verification succeeds

#### Scenario: Corrupted archive rejected
**Given** an exported archive with a modified or truncated entry
**When** import verifies it
**Then** import fails with an explicit error and does not commit corrupted entries

### Requirement: Tenant Erasure Workflow

Tenant/bucket erasure SHALL remove or retire metadata, versions, tombstones, and eligible replicas/backups/snapshots, cooperate with crypto-shredding key destruction, and respect Object Lock/legal holds.

#### Scenario: Erasure respects legal hold
**Given** a locked version under legal hold
**When** tenant erasure runs
**Then** protected data is refused/reported and not silently deleted

#### Scenario: Crypto-shredding evidence
**Given** per-tenant encryption keys are wired
**When** erasure destroys keys after eligible metadata removal
**Then** remaining ciphertext is unreadable and an auditable report records the actions without secret material

### Requirement: Auditable and Bounded Execution

Export/erasure SHALL be streaming/bounded, produce audit/evidence records, and map failures to explicit POSIX/S3 errors.

#### Scenario: Failure mid-export
**Given** a store error during export
**When** the stream fails
**Then** the command returns an explicit error, does not claim success, and leaves no partial commit on import

### Requirement: Protocol-Consistent Visibility

Export/erasure outcomes SHALL be consistent across S3/native/CLI surfaces where exposed, and protocol-specific tenant limitations SHALL be documented.

#### Scenario: Cross-protocol read after erasure
**Given** an erasure completed for a tenant
**When** a client reads via S3 or native path
**Then** tombstoned/erased data is not served and the result matches the documented tenant boundary
