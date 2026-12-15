# GC Pinning Reconciled with Object Lock

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1464

Protect selected blobs from reference-count GC without duplicating or weakening R10 Object Lock semantics.

## ADDED Requirements

### Requirement: Pinning Boundary and Precedence

GC pinning SHALL be a lifetime-protection mechanism distinct from S3 Object Lock; Object Lock/legal hold rules SHALL still govern protected versions and pinning SHALL NOT bypass them.

#### Scenario: Locked version delete
**Given** a version protected by COMPLIANCE retention or legal hold
**When** a delete or unpin path is attempted
**Then** Object Lock refusal semantics still apply and the version is not removed

### Requirement: Explicit Pin/Unpin with Authorization and Audit

Pin operations SHALL require authorization, record who/when/why (with optional expiry), and emit an audit entry; unpin SHALL release protection only when permitted.

#### Scenario: Pin protected blob
**Given** an authorized operator pins a blob with an expiry
**When** its namespace references drop to zero and GC runs
**Then** GC skips the blob until expiry/unpin and the audit log records the pin action

#### Scenario: Unauthorized pin attempt
**Given** a tenant/client lacks admin/pin permission
**When** it attempts to pin a blob
**Then** the request is denied with a POSIX/S3 permission error and audited

### Requirement: Durable and Replicated Pin State

Pin state SHALL be stored with metadata, replicated like other metadata, and recovered across restart; GC/scrub/rebuild/rebalance SHALL treat pinned blobs as live data.

#### Scenario: Restart preserves pin
**Given** a pinned blob and node restart
**When** GC runs after restart
**Then** the blob remains protected and readable

#### Scenario: Pin survives reference removal
**Given** a pinned blob whose last namespace reference is deleted
**When** delete propagation and GC complete
**Then** the blob is retained until unpin/expiry, then becomes collectible

### Requirement: Quota, Expiry, and Garbage Safety

Pinned blobs SHALL have documented quota counting and bounded metadata; expired pins SHALL release automatically with audit, and orphaned pin records SHALL be reconciled.

#### Scenario: Expiry releases
**Given** a pin with a past expiry timestamp
**When** the maintenance/GC pass runs
**Then** the pin expires, is audited, and the blob is collectible if unreferenced

### Requirement: Default-Preserving Compatibility and Supersession

Existing objects SHALL default to unpinned; the legacy draft semantics SHALL be superseded by this reconciliation in the repository and docs.

#### Scenario: Upgrade existing node
**Given** existing metadata without pin fields
**When** the node upgrades
**Then** GC behavior is unchanged for all unpinned objects
