# Current Limitations & Architecture Gaps

> Updated 2026-12-15. Earlier versions described metadata as local-only and
> had no scrub/rebuild; those capabilities are now implemented (R2, R6 v2, R8,
> R10). See [`docs/ARCHITECTURE.md`](../ARCHITECTURE.md) for the authoritative
> implementation details.

## Implemented (no longer gaps)

- **Distributed metadata catalog**: 256 shards, quorum writes, vector clocks,
  read repair, hinted handoff, version records (R6 v2; `src/p2p/metadata_*.go`).
- **Self-heal**: integrity scrub, quarantine, degraded reads, verified rebuild
  (R2; `src/storage/integrity.go`, `rebuild.go`).
- **Multi-tenancy**: declarative tenants, default-deny ACLs, quotas, tenant
  credentials, hash-chained audit log (R8; S3-gateway scoped).
- **S3 breadth**: versioning, lifecycle, notifications, object lock, tagging,
  multipart, range/conditional reads (R10 and follow-ups).
- **momofs**: directories, atomic rename, hardlinks, S3/native visibility, and
  streaming spool writes for large FUSE files.

## Remaining gaps

| Gap | Impact | Tracking |
|-----|--------|----------|
| No metadata WAL / scheduled snapshots / PITR verification | Recovery depends on manual `momo backup/restore` | #1457 |
| No FUSE byte-range/mmap coherence or POSIX/distributed locks | Concurrent POSIX writers/locks are not fully safe | #1458 |
| Raw backend never reclaims deleted space | Churn fragments the device; ENOSPC despite free logical space | #1460 |
| Per-tenant at-rest encryption not wired | Only node-wide key is used; `Rotate` refuses | #1444, #1445 |
| No portable export archive or full erasure workflow | GDPR portability/erasure requires manual steps | #1461 |
| No cross-replica shallow/deep anti-entropy | Divergence found only by access/scrub | #1440 |
| No placement fingerprint/epoch guard | Mixed configs can silently diverge | #1438 |
| Metadata shard count fixed at 256 | Scale ceiling | #1452 |
| No compression / erasure coding / physical tiers | Capacity and repair cost | #1426, #1427, #1453 |
| No full CRUSH tree or geo-stretch/multisite | Large/uneven/geo deployments limited | #1454, #1455 |
| Inline small files and object pinning specs are drafts only | Not implemented; require reconciliation with R10 Object Lock and current metadata | `openspec/changes/inline-small-files-v1/spec.md`, `openspec/changes/object-pinning-v1/spec.md` |
| No search/AI indexes | Metadata/content/semantic search not implemented | `docs/momofs/AI_SEARCH.md` (design only) |
