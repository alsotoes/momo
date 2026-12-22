# Single bbolt View for CASStore.Get

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1560

Collapse Get metadata and quarantine reads into one bbolt transaction.

## ADDED Requirements

### Requirement: Single View read metadata and quarantine

`CASStore.Get` SHALL read namespace hash, object metadata/path/modtime and
quarantine flag in one View, release the lock panic-safely, and open the blob
outside any transaction. Inline/striped paths SHALL reuse the resolved metadata.

#### Scenario: Existing local object

**Given** a stored local object
**When** Get runs
**Then** blob bytes and metadata return with fewer bbolt Views, allocations and
latency; nil-store panic still maps to EIO without leaking the read lock
