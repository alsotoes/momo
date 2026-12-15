# 0133-momofs-posix-coherence-v1

## Status
Proposed

## Confidence
Low

## Context
MomoFS currently buffers FUSE writes per handle and materializes a whole blob on Flush. `r4-momofs` still records mmap/byte-range correctness, POSIX locks, and scrub/heal/GC coexistence as follow-ups. Concurrent POSIX clients need coherent partial writes and locks without corrupting content-addressed blobs or interrupting rebuild/GC.

## Decision
- Byte-Range Writes: MomoFS SHALL support concurrent byte-range writes and mmap-backed updates with deterministic conflict semantics and correct persistence on Flush/fsync.
- mmap Correctness: Mapped reads/writes SHALL reflect the documented coherence rules and SHALL NOT expose unmaterialized data after crash/remount.
- POSIX Advisory Locks: The filesystem SHALL provide shared/exclusive advisory locks with bounded lease/lifetime semantics and safe behavior across local handles and coordinated nodes.
- Scrub and GC Coexistence: Live FUSE files and in-flight writes SHALL NOT be reclaimed or quarantined while a handle still references them; rebuild/scrub SHALL continue safely.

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

