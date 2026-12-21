# 0133-momofs-posix-coherence-v1

## Status
Proposed

## Confidence
Low

## Context
FUSE POSIX advisory byte-range locking needs a bounded local lock manager before
mount/distributed integration.

## Decision
- Advisory byte-range locks: `LockManager.Acquire` SHALL grant shared-shared/same-owner and reject incompatible overlapping exclusive/shared pairs with `EAGAIN`; `Unlock` missing SHALL return `ENOENT`; `Renew` extends leases; expired locks SHALL be ignored; invalid path/owner/lease/range SHALL return `EINVAL`.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1458
- PR: 
- Spec: `openspec/changes/momofs-posix-coherence-v1/`
- Blog: 

