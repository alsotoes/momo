# 0138-object-pinning-v1

## Status
Proposed

## Confidence
Low

## Context
The original `object-pinning-v1` draft mentors a `Pinned` flag to protect blobs from GC, using legal hold as a motivation. R10 Object Lock now provides WORM/retention/legal-hold semantics for S3 versions. Keeping both uncoordinated would duplicate compliance semantics and risk bypassing locks. However, GC pinning remains useful for internal/system blobs, cache-warm pinning, and deployments that need deletion protection outside versioned S3 locking.

## Decision
- Pinning Boundary and Precedence: GC pinning SHALL be a lifetime-protection mechanism distinct from S3 Object Lock; Object Lock/legal hold rules SHALL still govern protected versions and pinning SHALL NOT bypass them.
- Explicit Pin/Unpin with Authorization and Audit: Pin operations SHALL require authorization, record who/when/why (with optional expiry), and emit an audit entry; unpin SHALL release protection only when permitted.
- Durable and Replicated Pin State: Pin state SHALL be stored with metadata, replicated like other metadata, and recovered across restart; GC/scrub/rebuild/rebalance SHALL treat pinned blobs as live data.
- Quota, Expiry, and Garbage Safety: Pinned blobs SHALL have documented quota counting and bounded metadata; expired pins SHALL release automatically with audit, and orphaned pin records SHALL be reconciled.
- Default-Preserving Compatibility and Supersession: Existing objects SHALL default to unpinned; the legacy draft semantics SHALL be superseded by this reconciliation in the repository and docs.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: 

## References
- Issue: #1464
- PR: 
- Spec: `openspec/changes/object-pinning-v1/`
- Blog: 

