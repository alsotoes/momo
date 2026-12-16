# Authoritative finalTs Ordering on Overwrites

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1473

Ensure out-of-order writes cannot overwrite a newer object with a stale one
during mixed-mode replication, while preserving legacy zero-timestamp callers.

## ADDED Requirements

### Requirement: Authoritative Timestamp Recording

When a write carries a positive authoritative handshake timestamp, storage SHALL
record that timestamp as the stored modification time.

#### Scenario: Newer write becomes authoritative
**Given** an object is written with `finalTs = 100`
**When** an overwrite arrives with `finalTs = 200`
**Then** the write is applied and the stored metadata reflects `finalTs = 200`

### Requirement: Stale Overwrite Ignored

A write whose positive timestamp is older than the stored modtime SHALL be
ignored after draining its content, without changing blobs, refcounts,
namespace, paths, tombstones, or metadata.

#### Scenario: Delayed older write
**Given** an object is stored with `finalTs = 200`
**When** a delayed overwrite arrives with `finalTs = 100`
**Then** storage returns applied=false, drains the input, and leaves the
object and modtime unchanged

#### Scenario: Stale content is not stored
**Given** an object is stored with `finalTs = 200`
**When** a stale write with a new content hash arrives with `finalTs = 100`
**Then** the stale blob is not stored and the existing object remains readable

### Requirement: Server Propagation Through Optional Capability

Server coordinated writes SHALL pass `finalTs` to a store implementing the
optional timestamped capability; legacy stores without the capability SHALL
fall back to `Store.Put`.

#### Scenario: getFile propagates timestamp
**Given** a server upload with `finalTs = 200`
**When** the object is stored locally
**Then** the stored modtime is `200` and a later stale upload with `finalTs = 100`
is ignored without error

#### Scenario: Stale write skips side effects
**Given** a stale local write is ignored
**When** the server finishes handling it
**Then** it is treated as handled, S3 metadata/quorum publication is skipped,
and no error is returned

### Requirement: Legacy Compatibility

Writes with `finalTs <= 0` SHALL keep legacy behavior: wall-clock modtime and
unconditional overwrite.

#### Scenario: Legacy zero timestamp
**Given** an object was written with a positive timestamp
**When** a legacy `Put` or zero-timestamp write arrives
**Then** it overwrites with a wall-clock modtime as before
