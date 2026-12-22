# 0180-sonar-storage-cleanup-v1

## Status
Accepted

## Confidence
High

## Context
SonarCloud flags a `context.Context` struct field in `encrypted_blobstore` and
high cognitive complexity in `ApplyTombstone` and `CASStore.List`.

## Decision
- Storage behavior preserved: The change SHALL remove the context field and reduce cognitive complexity of tombstone application and listing while preserving lock, transaction, recovery, pin and error semantics.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1650
- PR: #1651
- Spec: `openspec/changes/sonar-storage-cleanup-v1/`
- Blog: 

