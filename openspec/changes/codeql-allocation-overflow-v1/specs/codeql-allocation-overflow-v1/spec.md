# Bounded Allocation Sizes

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1672

Prevent unbounded allocation arithmetic from untrusted payload lengths.

## ADDED Requirements

### Requirement: Payload allocations are bounded

`needleCRC`, `RPC.Encode` and `storeMetadataHint` SHALL never allocate based
on unchecked payload length values.

#### Scenario: Oversized RPC rejected

**Given** an RPC payload larger than `maxRPCPayloadSize`
**When** `Encode` is called
**Then** it returns nil, and `Send`/`Broadcast` report `EBADMSG` instead of
writing an invalid frame.

#### Scenario: Oversized metadata hint skipped

**Given** a metadata hint payload larger than the frame limit
**When** `storeMetadataHint` is called
**Then** no hint is stored.

#### Scenario: Needle CRC remains compatible

**Given** a needle hash and payload
**When** `needleCRC` runs incrementally
**Then** the CRC32C value matches the existing read path.
