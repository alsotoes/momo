# 0156-read-consistency-v1

## Status
Proposed

## Confidence
Low

## Context
Writes support `write_quorum` and metadata writes use W-of-M, but reads were
always any-replica/single-survivor. Critical reads could not demand quorum and
there was no explicit policy or error mapping when too few replicas answered.

## Decision
- Configurable read quorum policy: `[consistency] read_quorum` SHALL accept `any` (default), `quorum`, or `all`; other values fail config load with `EINVAL`.
- Metadata read quorum: `MetadataRPCProvider.ResolveMetadata` SHALL count local and remote responses (including not-found replies) and require 1 for `any`, strict majority for `quorum`, or all replicas for `all`. Shortfall SHALL return `EIO`; vector-clock ordering, repair, and delete handling remain unchanged.
- Blob read quorum: `CASStore.openVerifiedBlob` SHALL enforce the configured policy using local presence plus verified survivor Fetch streams whose bytes re-hash to the content hash. Shortfall or stale bytes SHALL return `EIO`.
- Error mapping and telemetry: Quorum failures SHALL surface as POSIX `EIO` (mapped by S3/native error layers) and be auditable via existing error logs/metrics; default behavior and latency remain unchanged.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: docs/blog/posts/109-read-quorum-when-any-is-not-enough.md

## References
- Issue: #1443
- PR: 
- Spec: `openspec/changes/read-consistency-v1/`
- Blog: docs/blog/posts/109-read-quorum-when-any-is-not-enough.md

