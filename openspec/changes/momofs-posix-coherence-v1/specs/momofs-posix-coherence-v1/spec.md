# momofs POSIX Coherence Phase 1

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1458

Provide local POSIX advisory byte-range locks with bounded lease expiry.

## ADDED Requirements

### Requirement: Advisory byte-range locks

`LockManager.Acquire` SHALL grant shared-shared/same-owner and reject
incompatible overlapping exclusive/shared pairs with `EAGAIN`; `Unlock` missing
SHALL return `ENOENT`; `Renew` extends leases; expired locks SHALL be ignored;
invalid path/owner/lease/range SHALL return `EINVAL`.

#### Scenario: Shared then exclusive conflict

**Given** shared lock on /f range 0-10 by a and b
**When** c requests exclusive 0-10
**Then** returns EAGAIN; exclusive 20-25 succeeds

#### Scenario: Expiry releases lock

**Given** locks with one-second lease and clock advanced past expiry
**When** ActiveLocks runs
**Then** count is zero and new exclusive lock succeeds
