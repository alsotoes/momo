# 0160-placement-identity-v1

## Status
Proposed

## Confidence
Low

## Context
Nodes computed targets from local config; differing weights, drain flags or
domains silently diverged. Operators need a fingerprint, mismatch guard, and
pre-rollout placement-diff tool.

## Decision
- Canonical fingerprint: `PlacementFingerprint` SHALL be deterministic over sorted node identity, address, normalized domain, weight, drain flag and algorithm version; reordered nodes SHALL yield the same fingerprint; weight/domain/drain changes SHALL alter it.
- Gossip mismatch guard: Peers SHALL advertise bounded placement fingerprints via `MsgPlacement` (malformed/oversized -> `EBADMSG`); mismatch SHALL be logged/audited, exposed in metrics and `/health/detailed` `placement`, and new writes SHALL be refused while reads stay available.
- Placement-diff tool: `DiffPlacements` and `-imp placement-diff -config A -config2 B` SHALL sample deterministic hashes and report movement percentage, domain violations and capacity skew; nil maps fail with `EINVAL`.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1438
- PR: 
- Spec: `openspec/changes/placement-identity-v1/`
- Blog: 

