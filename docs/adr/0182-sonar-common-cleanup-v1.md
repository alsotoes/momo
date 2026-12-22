# 0182-sonar-common-cleanup-v1

## Status
Accepted

## Confidence
High

## Context
SonarCloud flags high cognitive complexity in `GetConfig` (138),
`loadGlobalConfig` (77), `loadStorageConfig` (40), `loadDaemons` (34) and
`ClusterMap.Placement` (37).

## Decision
- Config and placement behavior preserved: The change SHALL extract config-loading and CRUSH placement helpers while preserving configuration defaults, validation errors, and deterministic placement ordering.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1654
- PR: #1655
- Spec: `openspec/changes/sonar-common-cleanup-v1/`
- Blog: 

