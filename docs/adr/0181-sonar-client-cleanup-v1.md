# 0181-sonar-client-cleanup-v1

## Status
Accepted

## Confidence
High

## Context
SonarCloud flags `client.Connect` cognitive complexity 55, too many parameters
on `Connect`/`ConnectStream`, and ungrouped same-type string parameters on
`Connect`, `ConnectStream`, and `Download`.

## Decision
- Client API signatures cleaned: The change SHALL replace long positional argument lists with option structs, group same-type parameters, and reduce `Connect`/`Download` complexity while preserving upload and download semantics, error mappings and cache behaviour.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1652
- PR: #1653
- Spec: `openspec/changes/sonar-client-cleanup-v1/`
- Blog: 

