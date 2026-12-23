# 0197-snapshot-routes-v1

## Status
Accepted

## Confidence
High

## Context
Storage-level snapshots (#1441 per-bucket, #1457 whole-store) had no HTTP
surface, so S3 clients could not create, list, restore or drop them.

## Decision
- Snapshot routes: The gateway SHALL provide `PUT /{bucket}?snapshot`, `GET /{bucket}?snapshots`, `POST /{bucket}?snapshot-restore&snapshot-id=…` and `DELETE /{bucket}?snapshot&snapshot-id=…` when the store implements the snapshot capability, and `501 NotImplemented` otherwise.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/114-snapshot-routes-where-the-client-is.md

## References
- Issue: #1578
- PR: #1681
- Spec: `openspec/changes/snapshot-routes-v1/`
- Blog: docs/blog/posts/114-snapshot-routes-where-the-client-is.md

