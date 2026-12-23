# 0190-codeql-log-injection-v1

## Status
Accepted

## Confidence
High

## Context
CodeQL reports 32 `go/log-injection` medium alerts across 15 files. Values such
as object keys, paths, remote addresses, bucket names and errors reach
`log.Printf` without a CodeQL-recognized sanitizer barrier; the previous
`SanitizeLog` fast path and custom byte loop were not recognized.

## Decision
- Log values pass a recognized sanitizer: User-controlled names, keys, paths, addresses and errors SHALL be passed through `common.SanitizeLog` before `log.Printf`, and the sanitizer SHALL remove CR and LF via `strings.ReplaceAll`.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1674
- PR: #1675
- Spec: `openspec/changes/codeql-log-injection-v1/`
- Blog: 

