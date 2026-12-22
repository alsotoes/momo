# 0183-sonar-momo-crypto-cleanup-v1

## Status
Accepted

## Confidence
High

## Context
SonarCloud flags `writeStreamFooter` having 8 parameters (`go:S107`) and the
`momo.Run` CLI entry point having cognitive complexity 39 (`go:S3776`).

## Decision
- CLI and stream footer behavior preserved: The change SHALL group stream footer buffers and split the CLI entry point into handlers while preserving all flags, exit codes, log strings and streaming ciphertext bytes.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1656
- PR: #1657
- Spec: `openspec/changes/sonar-momo-crypto-cleanup-v1/`
- Blog: 

