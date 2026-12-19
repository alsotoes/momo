# 0164-placement-epoch-v1

## Status
Proposed

## Confidence
Low

## Context
#1438 detected fingerprint mismatch but carried no configuration epoch; rolling
changes need epoch-aware detection while keeping reads available.

## Decision
- Epoch-aware placement payload: `EncodePlacementInfo`/`DecodePlacementInfo` SHALL encode `fingerprint|epoch` bounded to 128 bytes, decode legacy fingerprint-only as epoch 0, and reject empty/oversized/malformed payloads with `EBADMSG`/`EINVAL`.
- Epoch mismatch guard: Daemon SHALL advertise `[global] placement_epoch` with fingerprint and compare peer info; differing fingerprint or epoch SHALL log audit, mark mismatch (metrics/health), and refuse new writes while reads remain available.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1520
- PR: 
- Spec: `openspec/changes/placement-epoch-v1/`
- Blog: 

