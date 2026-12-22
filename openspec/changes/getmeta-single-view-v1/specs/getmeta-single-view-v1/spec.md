# Single bbolt View for GetMeta

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1556

Read GetMeta metadata from one bbolt transaction.

## ADDED Requirements

### Requirement: Single transaction metadata read

`CASStore.readMetaLocalTx` SHALL resolve tombstone, namespace hash, object
metadata, path and modtime inside one bbolt `View` with one `[]byte(name)`
conversion, returning the same errors as before.

#### Scenario: Existing object

**Given** an object stored in CAS
**When** GetMeta runs
**Then** metadata returns from one View and the benchmark records fewer
allocations than the two-View path
