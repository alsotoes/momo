# 0153-crush-tree-placement-v1

## Status
Proposed

## Confidence
Low

## Context
CRUSH lite (flat weighted rendezvous) is default; an opt-in tree placement lets
operators test domain-aware tree selection behind a distinct fingerprint without
changing existing clusters.

## Decision
- Opt-in tree selection: When `TreePlacement`/`placement_crush_tree` is enabled, Placement SHALL select one node per failure domain by deterministic score then fill remaining replicas; disabled/default behavior SHALL remain flat weighted rendezvous. Fingerprint SHALL differ between algorithms.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1454
- PR: 
- Spec: `openspec/changes/crush-tree-placement-v1/`
- Blog: 

