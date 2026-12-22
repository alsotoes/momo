# 0126-fuse-streaming-v1

## Status
Accepted

## Confidence
High

## Context
`momofs.Create` reads the whole content into memory (`io.ReadAll` bounded by
the object cap) before hashing and storing. That makes the FUSE path OOM-prone
and forces a separate 1 GiB FUSE cap even though the storage limit can be much
larger.

## Decision
- Bounded Memory: A FUSE create/write SHALL NOT allocate memory proportional to the file size.
- Single Hash Pass: The content SHALL be hashed exactly once while streaming to the spool, and the stored object SHALL be verified against that hash.
- Cleanup: The spool SHALL be removed on success, failure, cancellation, and after recovery of a crashed process.
- Follow the Storage Limit: After the streaming path is in place, FUSE SHALL use `[storage] max_object_size` and MUST NOT keep a separate, smaller default cap.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/088-fuse-writes-should-not-fit-in-ram.md

## References
- Issue: #1414
- PR: #1431
- Spec: `openspec/changes/fuse-streaming-v1/`
- Blog: docs/blog/posts/088-fuse-writes-should-not-fit-in-ram.md

