# 0191-codeql-path-sanitizer-v1

## Status
Accepted

## Confidence
High

## Context
CodeQL still reports six `go/path-injection` highs in `LocalBlobStore` because
the custom `validateBlobHash`/`HasPathTraversalChars` checks are not recognized
path sanitizers.

## Decision
- Blob paths pass filepath.IsLocal: `LocalBlobStore.blobPath` SHALL validate its relative path with `filepath.IsLocal` and return `syscall.EINVAL` on failure before any filesystem operation.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1676
- PR: #1677
- Spec: `openspec/changes/codeql-path-sanitizer-v1/`
- Blog: 

