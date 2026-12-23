# 0176-blob-hash-dot-components-v1

## Status
Accepted

## Confidence
High

## Context
Striped large objects store stripe blobs as `hash.stripe.N`. The first strict
validator rejected all dots, breaking striping. The traversal guard only needs
to reject path components that resolve to `.` or `..`.

## Decision
- Dots allowed only as safe components: `LocalBlobStore` SHALL accept dots in blob names such as `hl.stripe.0` and reject names whose full value or fixed 2-character path components are `.` or `..`.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1670
- PR: #1671
- Spec: `openspec/changes/blob-hash-dot-components-v1/`
- Blog: 

