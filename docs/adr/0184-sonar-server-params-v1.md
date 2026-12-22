# 0184-sonar-server-params-v1

## Status
Accepted

## Confidence
High

## Context
SonarCloud flags `go:S8209` parameter grouping in `rebalanceCycle` and
`downgradeToServerSideMode`; editing `rebalanceCycle` also surfaces its
cognitive complexity 23 in golangci-lint.

## Decision
- Rebalance behavior preserved: The change SHALL group parameters and split rebalance helpers while preserving disk watermarks, access-heat ordering, count guard and push/drop semantics.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1658
- PR: #1659
- Spec: `openspec/changes/sonar-server-params-v1/`
- Blog: 

