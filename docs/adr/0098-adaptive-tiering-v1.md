# 0098-adaptive-tiering-v1

## Status
Proposed

## Confidence
Medium

## Context
Tiering needs explicit node capability tags and a safe placement policy before
physical migration.

## Decision
- Capability tags and config: `[daemon.N] tier` SHALL accept hot/warm/cold or empty (`EINVAL` otherwise) and SHALL be included in placement identity; `[tiering] enabled` requires a valid `preferred_tier`.
- Preferred tier placement and fallback: When enabled, Placement SHALL restrict eligible nodes to preferred tier if any exist, otherwise fall back to all eligible nodes; disabled preserves behavior.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Partial
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1453
- PR: #1533
- Spec: `openspec/changes/adaptive-tiering-v1/`
- Blog: 

