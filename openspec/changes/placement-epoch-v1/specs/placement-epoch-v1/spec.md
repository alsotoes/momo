# Placement Epoch Guard

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1520

Carry a placement configuration epoch with fingerprint advertisements and fail
closed on mismatch while reads remain available.

## ADDED Requirements

### Requirement: Epoch-aware placement payload

`EncodePlacementInfo`/`DecodePlacementInfo` SHALL encode `fingerprint|epoch`
bounded to 128 bytes, decode legacy fingerprint-only as epoch 0, and reject
empty/oversized/malformed payloads with `EBADMSG`/`EINVAL`.

#### Scenario: Epoch round-trip and legacy

**Given** fingerprint and epoch 42
**When** encoded then decoded
**Then** fingerprint/epoch equal inputs; legacy payload yields epoch 0; malformed
returns error

### Requirement: Epoch mismatch guard

Daemon SHALL advertise `[global] placement_epoch` with fingerprint and compare
peer info; differing fingerprint or epoch SHALL log audit, mark mismatch
(metrics/health), and refuse new writes while reads remain available.

#### Scenario: Higher peer epoch

**Given** local epoch 1 and peer epoch 2
**When** observer runs
**Then** mismatch is set and new writes are refused
