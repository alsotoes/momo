# 0125-erasure-coding-v1

## Status
Proposed

## Confidence
Low

## Context
Replication stores full copies. For large, durable datasets that means 3x or
5x overhead. Erasure coding stores k data shards plus m parity shards and
survives any m losses, cutting overhead while keeping the cluster usable from
any node.

## Decision
- Mode 4 Configuration: The system SHALL support an erasure-coded replication mode with configurable k, m, and shard size, validated at load.
- Shard Placement: Shards SHALL be placed via CRUSH with the failure-domain spread of the existing placement, and shard identity SHALL be derived from the object hash, index, and EC parameters.
- Object Descriptor: Object metadata SHALL record the EC descriptor (k, m, shard size, original size, shard keys) so later reads never depend on current configuration.
- Reconstruct From Any Node: A read SHALL succeed with any k verified shards fetched from their holders.
- Repair and GC: Scrub/rebuild SHALL detect missing or corrupt shards and recompute them; GC SHALL release every shard when the object is deleted.
- Mixed-Mode Compatibility: Existing modes 0–3 SHALL remain unchanged; mode 4 writes are new objects and all modes read per-object.
- Explicit Selection Only: The polymorphic controller SHALL NOT auto-select mode 4 in v1.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1427
- PR: 
- Spec: `openspec/changes/erasure-coding-v1/`
- Blog: 

