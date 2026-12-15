# Filtered Metadata Search and Secondary Indexes

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1465

Provide bounded, indexed metadata filtering and pagination across local and distributed metadata without full scans.

## ADDED Requirements

### Requirement: Bounded Filter Matrix

Search SHALL support a documented set of filters (path prefix, bucket/tenant, size range, modified-time range, content type, tags, user metadata) with validated value bounds and cursor pagination.

#### Scenario: Size range query
**Given** objects with varied sizes
**When** a search requests `size >= 1MiB` with a page limit
**Then** matching objects are returned in deterministic cursor order using the index, not a full scan

#### Scenario: Unsupported filter
**Given** a filter outside the documented matrix (e.g. arbitrary regex)
**When** search is requested
**Then** it is refused with an explicit bounded error rather than scanning unboundedly

### Requirement: Transactional Index Maintenance

Secondary indexes SHALL be updated atomically with metadata writes/deletes/versions and SHALL support rebuild/repair after restore or corruption detection.

#### Scenario: Write then query
**Given** a metadata write commits
**When** search queries the affected field
**Then** the new object is immediately visible under the same consistency rules as metadata

#### Scenario: Rebuild after restore
**Given** restored metadata with missing/stale indexes
**When** index rebuild runs
**Then** queries return the restored dataset and progress/errors are observable

### Requirement: Distributed and Tenant-Safe Execution

Distributed search SHALL query shard owners/peers with bounded fan-out/deadlines, enforce ACL/tenant filtering before returning results, and expose partial-failure behavior.

#### Scenario: Tenant isolation
**Given** two tenants with objects matching a query
**When** tenant A runs the search
**Then** no tenant B metadata is returned or counted

#### Scenario: Peer timeout
**Given** a metadata replica/peer times out during distributed search
**When** the query runs
**Then** the response follows the documented partial-failure policy and never silently forges completeness

### Requirement: Query Resource Bounds

Search SHALL bound result counts, filter sizes, index memory/disk growth, and per-request CPU/time.

#### Scenario: Excessive page limit
**Given** a client requests more results than the configured maximum
**When** search executes
**Then** the limit is clamped or refused per documented rule with bounded memory
