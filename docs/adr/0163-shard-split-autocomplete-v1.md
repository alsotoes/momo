# 0163-shard-split-autocomplete-v1

## Status
Proposed

## Confidence
Low

## Context
#1452 left `CompleteSplit` manual with no verification. Operators need a checked
commit path and opt-in auto-complete without background goroutines.

## Decision
- Split verification: `VerifySplit` SHALL fail with `ENOTSUP` without an active split and `EINVAL` for invalid pending count/nodes; on success it SHALL sample bounded migration unions (64 keys) and verify non-empty replicas. `CompleteIfVerified` SHALL commit only when verification passes.
- Opt-in auto-complete: `MetadataRPCProvider.AutoCompleteSplit` SHALL do nothing unless `metadata_shard_split_auto_complete` is enabled (default false) and a split is migrating; `MigrationStatus` SHALL report state and verification error.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1519
- PR: 
- Spec: `openspec/changes/shard-split-autocomplete-v1/`
- Blog: 

