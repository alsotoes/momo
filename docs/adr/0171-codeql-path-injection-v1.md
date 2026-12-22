# 0171-codeql-path-injection-v1

## Status
Accepted

## Confidence
High

## Context
CodeQL reported six `go/path-injection` high alerts in `LocalBlobStore`.
`common.HasPathTraversalChars` rejects separators and the exact string `..`,
but `blobPath` slices fixed offsets from the hash into path components. Hashes
such as `......` or `aa..bb` create `..` components and escape `base/blobs`.

## Decision
- Blob hashes cannot escape storage: `LocalBlobStore` SHALL reject any hash that is empty or contains characters outside `A-Za-z0-9_-` before constructing or using a filesystem path.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1668
- PR: #1671
- Spec: `openspec/changes/codeql-path-injection-v1/`
- Blog: 

