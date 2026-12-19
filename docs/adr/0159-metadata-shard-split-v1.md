# 0159-metadata-shard-split-v1

## Status
Proposed

## Confidence
Low

## Context
The metadata ring had a fixed 256-shard ceiling. Growing metadata volume needs a
versioned, bounded split protocol that preserves quorum and existing data.

## Decision
- Versioned split lifecycle: `Ring.BeginSplit` SHALL double shard count up to a cap, increment version, and enter migrating state with pending shards; dry-run SHALL not mutate; a second begin while migrating SHALL fail `EBUSY`; `CompleteSplit` SHALL atomically commit pending shards; `AbortSplit` SHALL restore the previous ring; empty rings SHALL refuse split.
- Quorum-safe migration routing: During migration `MigrationReplicas(key,M)` SHALL return the deduped union of old and pending replica sets; metadata provider reads/writes/deletes SHALL use that union while migrating so both sides converge without losing records.
- Trigger policy and compatibility: `MaybeSplit` SHALL trigger only when object count reaches threshold (0 disabled), not already migrating, and within max cap; dry-run reports plan; `[momofs] metadata_shard_split_*` config validates (`EINVAL` invalid bounds); default 256-shard deployments unchanged.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1452
- PR: 
- Spec: `openspec/changes/metadata-shard-split-v1/`
- Blog: 

