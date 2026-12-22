# 0120-max-object-size-v1

## Status
Accepted

## Confidence
High

## Context
The 1 GiB object limit is a compile-time constant enforced independently in
storage, the S3 gateway, the server, and the client. Large-object workloads
cannot use the cluster without a rebuild, and raising only one layer would let
the server accept data a backend then rejects.

## Decision
- Configurable Object Limit: The daemon SHALL read the object limit from `[storage] max_object_size` in bytes, default 1 GiB, with a hard ceiling of 5 TiB.
- S3 Semantics: The S3 gateway SHALL limit a single PUT to 5 GiB, a multipart part to 5 GiB, and the assembled object to `max_object_size`.
- One Limit Everywhere: Storage backends, the S3 gateway, server metadata validation, and the client pre-check SHALL consume the same resolved limit.
- FUSE Keeps a Memory-Safe Cap: FUSE SHALL keep a separate 1 GiB object cap, adjustable programmatically with `momofs.WithMaxObjectSize`, and MUST NOT inherit the storage limit until its write path streams (#1414).
- Invalid Values Are Refused: The loader SHALL reject zero, negative, or above-ceiling values with an error naming the key.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/083-one-limit-everywhere.md

## References
- Issue: #1413
- PR: #1415
- Spec: `openspec/changes/max-object-size-v1/`
- Blog: docs/blog/posts/083-one-limit-everywhere.md

