# Lifecycle AbortIncompleteMultipartUpload

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1639

Support the S3 lifecycle rule action that aborts incomplete multipart uploads
after a number of days, applied per bucket/prefix.

## ADDED Requirements

### Requirement: Parse and round-trip the abort action

Lifecycle PUT SHALL accept `AbortIncompleteMultipartUpload` with
`DaysAfterInitiation > 0` (other values fail `EINVAL`), alone or with other
actions, and GET SHALL return it unchanged.

#### Scenario: Rule round-trips

**Given** a rule with prefix `uploads/` and DaysAfterInitiation 3
**When** the configuration is put and fetched
**Then** the abort action is preserved

#### Scenario: Invalid threshold rejected

**Given** DaysAfterInitiation 0
**When** the configuration is parsed
**Then** validation fails with EINVAL

### Requirement: Reaper applies the stricter deadline

An enabled abort rule whose prefix matches an upload SHALL expire it after
`DaysAfterInitiation` days when that is stricter than the global
`multipart_upload_ttl`; it SHALL never keep an upload longer than the global
TTL. Global `0` still disables reaping entirely.

#### Scenario: Rule expires earlier than global TTL

**Given** global TTL 30 days and an enabled 3-day abort rule for `uploads/`
**When** a 4-day-old upload for `uploads/a` is swept
**Then** the upload is reaped and a non-matching upload survives

#### Scenario: Longer rule never extends global TTL

**Given** global TTL 24h and a 10-day abort rule
**When** a 48h-old upload is swept
**Then** the upload is reaped by the global TTL
