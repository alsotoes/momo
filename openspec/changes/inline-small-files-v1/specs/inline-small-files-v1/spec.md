# Inline Small Blobs

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1462

Store eligible small payloads inline in metadata (opt-in) while preserving
default behavior and composition safety.

## ADDED Requirements

### Requirement: Opt-in inline threshold

`[storage] inline_max_size` SHALL default 0 (disabled), accept 0..65536 and
reject invalid (`EINVAL`); factory SHALL disable inline with audit log when
encryption or gzip compression is active.

#### Scenario: Disabled default

**Given** inline_max_size=0
**When** objects are put
**Then** all blobs use backend and reads are unchanged

### Requirement: Inline round-trip and fallback

Eligible payloads (size<=threshold, exact read) SHALL store in `inline_blobs`
in the metadata tx and Get SHALL return them without backend access; larger
payloads SHALL use backend; inline data SHALL survive restart and be cleaned by
GC orphan deletion.

#### Scenario: Inline vs large

**Given** threshold 64
**When** 11-byte object and 100-byte object are put
**Then** small is inline (not in backend), large is backend; both read back

#### Scenario: Restart

**Given** inline object stored and store reopened
**When** Get runs
**Then** original payload returns
