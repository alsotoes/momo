# Erasure-Coded Replication Phase 1

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1427

Provide the erasure codec foundation for mode 4 with k data + m parity shards
and below-k refusal.

## ADDED Requirements

### Requirement: Encode and reconstruct

`EncodeErasure(data,k,m)` SHALL return k systematic data + m parity equal-length
shards bounded k+m<=32 (`EINVAL`); `ReconstructErasure` SHALL recover data from
any k shards and refuse below k (`EIO`).

#### Scenario: Tolerate two losses

**Given** k=4,m=2 encode of body
**When** one data and one parity shard are nil
**Then** reconstruction recovers original bytes; nil third shard fails EIO
