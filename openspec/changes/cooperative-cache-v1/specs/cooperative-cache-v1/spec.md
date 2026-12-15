# Cooperative Peer Cache and Persistent Client Cache

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1466

Spread hot read load to cached copies and allow safe persistent client caching without changing durability or authorization.

## ADDED Requirements

### Requirement: Cooperative Cache Advertisement

When enabled, nodes SHALL advertise bounded cached-blob availability and capacity through existing P2P/gossip mechanisms and SHALL select cached peers only as read candidates after verifying content.

#### Scenario: Hot blob read from peer cache
**Given** node B fetched and cached a blob originally on node A
**When** node C reads the same blob and B is a healthy cached candidate
**Then** C may fetch verified bytes from B and the read succeeds

#### Scenario: Cache is not a replica
**Given** only one durable replica plus cached copies exist
**When** scrub/rebuild computes replica count
**Then** the cached copies are not counted as durable replicas and under-replication is still repaired

### Requirement: Bounded Expiry and Eviction

Cache entries SHALL obey configured memory/disk bounds and expiry/eviction, and stale/corrupt cached bytes SHALL fall back to a durable source.

#### Scenario: Corrupt cache entry
**Given** a cached copy fails content verification
**When** a read selects it
**Then** the entry is discarded and the read retries/falls back to a verified durable replica

#### Scenario: Capacity pressure
**Given** the cache reaches its configured bound
**When** a new entry is inserted
**Then** deterministic eviction keeps memory/disk within bounds

### Requirement: Persistent Client Cache Safety

An optional client-side disk cache SHALL validate cached metadata version/ETag before serving, SHALL survive restart, and SHALL fall back to the server on mismatch/corruption.

#### Scenario: Stale client cache
**Given** a client has a cached object at metadata version V1 and the server is at V2
**When** the client checks/reads the object
**Then** it does not serve the stale V1 bytes and refreshes from the server

#### Scenario: Restart reuse
**Given** a valid persistent cache entry and matching metadata version
**When** the client restarts
**Then** it can serve the entry without network fetch and still verifies integrity

### Requirement: Tenant and Authorization Isolation

Cache lookup/storage SHALL respect tenant and ACL boundaries and SHALL never serve cached data across tenants or to unauthorized clients.

#### Scenario: Cross-tenant cache miss
**Given** tenant A cached an object with identical content hash
**When** tenant B requests it without authorization
**Then** tenant B is denied and no cache content is disclosed

### Requirement: Default-Preserving and Observable

Cache features SHALL be explicitly configured, bounded, and observable; disabled settings SHALL preserve current behavior.

#### Scenario: Feature disabled
**Given** cooperative and persistent cache settings are absent
**When** reads occur
**Then** existing cache/read behavior is unchanged and no advertisements are emitted
