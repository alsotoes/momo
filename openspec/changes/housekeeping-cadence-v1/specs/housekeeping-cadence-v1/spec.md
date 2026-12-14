# Housekeeping Cadence Follows Retention and TTL

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1423

Make periodic cleanup keep pace with the retention or TTL it enforces, without
new knobs and without changing the default cadence.

## ADDED Requirements

### Requirement: Audit Cadence

The audit prune loop SHALL run twice per retention window, clamped to
[10 minutes, 24 hours].

#### Scenario: Short retention
**Given** `[audit] retention_days=1`
**When** the loop starts
**Then** it prunes every 12 hours

#### Scenario: Default retention
**Given** the default 365 days
**When** the loop starts
**Then** it keeps the historical 24-hour cadence

### Requirement: Multipart Cadence

The multipart reaper SHALL sweep twice per upload TTL, clamped to
[1 minute, 10 minutes].

#### Scenario: Short TTL
**Given** `multipart_upload_ttl=5m`
**When** the reaper starts
**Then** it sweeps every 2 minutes 30 seconds

#### Scenario: Default TTL
**Given** the default 24 hours
**When** the reaper starts
**Then** it keeps the historical 10-minute cadence

### Requirement: Bounded Cost

Neither cadence SHALL fall below its floor or rise above its cap, so short
windows do not create a busy loop and long windows do not delay cleanup
unboundedly.

#### Scenario: Very short TTL
**Given** `multipart_upload_ttl=1m`
**When** the interval is computed
**Then** it is clamped to 1 minute

### Requirement: Documentation Inventory

The repository SHALL document implemented and remaining adaptive gaps.

#### Scenario: Next survey
**Given** a new adaptive-value request
**When** the contributor opens the reference
**Then** they see status, risk, precedent, and trigger for each candidate
