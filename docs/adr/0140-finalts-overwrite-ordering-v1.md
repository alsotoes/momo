# 0140-finalts-overwrite-ordering-v1

## Status
Accepted

## Confidence
High

## Context
Mixed-mode transitions (`Chain`/`Splay` vs parallel `PrimarySplay`) and
concurrent client uploads can deliver an older write after a newer one. The
storage core recorded modtime with `time.Now()` and overwrote namespace,
object refcount, paths, and tombstones unconditionally, so a delayed stale
write could silently win.

## Decision
- Authoritative Timestamp Recording: When a write carries a positive authoritative handshake timestamp, storage SHALL record that timestamp as the stored modification time.
- Stale Overwrite Ignored: A write whose positive timestamp is older than the stored modtime SHALL be ignored after draining its content, without changing blobs, refcounts, namespace, paths, tombstones, or metadata.
- Server Propagation Through Optional Capability: Server coordinated writes SHALL pass `finalTs` to a store implementing the optional timestamped capability; legacy stores without the capability SHALL fall back to `Store.Put`.
- Legacy Compatibility: Writes with `finalTs <= 0` SHALL keep legacy behavior: wall-clock modtime and unconditional overwrite.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/092-an-older-write-should-not-win.md

## References
- Issue: #1473
- PR: #1477
- Spec: `openspec/changes/finalts-overwrite-ordering-v1/`
- Blog: docs/blog/posts/092-an-older-write-should-not-win.md

