# 0186-sonar-p2p-metadata-cleanup-v1

## Status
Accepted

## Confidence
High

## Context
SonarCloud flags `MetadataRPCProvider.handleReplicateMetadata` cognitive
complexity 31.

## Decision
- Replication handler behavior preserved: The change SHALL extract decoding and reply helpers while preserving field extraction, rejection and `PutWithMetadata` semantics.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1662
- PR: #1663
- Spec: `openspec/changes/sonar-p2p-metadata-cleanup-v1/`
- Blog: 

