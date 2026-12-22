# 0172-geo-stretch-multisite-v1

## Status
Proposed

## Confidence
Medium

## Context
DD-5 requires async cross-region without a central coordinator; the issue is a
design-first item ("do not implement ad hoc").

## Decision
- Explicit modes: The design SHALL distinguish Mode A synchronous two-zone stretch (majority + witness write floor, minority site read-only) from Mode B asynchronous multisite (local commit + bounded WAN replication, per-bucket/tenant sync policy with RPO). Single-region default SHALL remain unchanged.
- Compatibility and rollback: Design SHALL define placement identity/epoch inclusion of site/witness, metadata replication across sites, conflict handling via existing vector clocks/LWW, and rollback to single-region default.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Planned
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1455
- PR: #1534
- Spec: `openspec/changes/geo-stretch-multisite-v1/`
- Blog: 

