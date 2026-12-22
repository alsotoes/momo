# 0139-progressive-file-layout-v1

## Status
Proposed

## Confidence
Low

## Context
Lustre's Progressive File Layout (PFL) lets a file evolve from inline/small layout to striped layout as it grows, transparent to readers. Momo currently replicates/streams objects whole; large objects cannot use parallel multi-node stripe reads and have no layout descriptor. PFL provides a foundation for large-object performance without forcing erasure coding on every object.

## Decision
- Layout Descriptor: Object metadata SHALL record a versioned layout descriptor (inline, single-blob, or striped with stripe size, part count, and placement) when layout changes are enabled.
- Transparent Multi-Part Reads: Readers SHALL verify and reassemble striped objects transparently through S3/native/FUSE APIs, with bounded streaming memory and explicit errors for missing/corrupt parts.
- Placement and Compatibility Safety: Enabling striping SHALL require placement consistency/fingerprint validation and SHALL refuse mixed/layout-unknown reads rather than misassembling bytes.
- Repair and Lifecycle Integration: Striped object parts SHALL be covered by checksums, scrub, rebuild, GC, version records, and bounded recovery QoS.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1463
- PR: #1530
- Spec: `openspec/changes/progressive-file-layout-v1/`
- Blog: 

