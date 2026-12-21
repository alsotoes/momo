# Large-Object Striping

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1463

Opt-in stripe large objects while preserving default behavior.

## ADDED Requirements

### Requirement: Opt-in stripe threshold

`[storage] large_object_stripe_size` SHALL default 0 (disabled), accept 0 or
>=4096 (`EINVAL` otherwise); small/default objects SHALL keep single-blob path.

#### Scenario: Invalid threshold

**Given** stripe size 100
**When** SetStripeSize runs
**Then** returns EINVAL

### Requirement: Striped round-trip

Objects larger than threshold SHALL store striped blobs + metadata record and
Get SHALL reassemble identical bytes including after restart.

#### Scenario: Large object round-trip

**Given** stripe size 4096
**When** 10000-byte object is put then read before/after restart
**Then** bytes match original; 5-byte object round-trips unchanged
