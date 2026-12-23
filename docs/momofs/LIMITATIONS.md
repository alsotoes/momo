# Current Limitations & Architecture Gaps

> Updated 2026-12-23. Earlier versions described metadata as local-only and had
> no scrub/rebuild; those capabilities shipped long ago (R2, R6 v2, R8, R10)
> and the 2026-12 wave landed inline files, striping, pinning, snapshots,
> compression, tiering, shard splitting, placement identity, raw reclaim,
> auto-drain, tenant archive/encryption wiring and RecoveryQoS. See
> [`docs/ARCHITECTURE.md`](../ARCHITECTURE.md) for the authoritative details.

## Implemented (no longer gaps)

- **Distributed metadata catalog**: 256 shards, quorum writes, vector clocks,
  read repair, hinted handoff with bounded replay sweep, version records,
  dynamic shard split with verified auto-completion (#1446, #1452, #1519).
- **Self-heal**: integrity scrub with shallow/deep depth (#1440), quarantine,
  degraded reads, verified rebuild, unified RecoveryQoS (#1439), raw-backend
  free-extent reuse (#1460).
- **Multi-tenancy**: declarative tenants, default-deny ACLs, quotas, tenant
  credentials, hash-chained audit log, per-tenant encryption wrapper with
  rotation (#1444, #1445), portable export and verified erasure (#1461).
- **S3 breadth**: versioning, lifecycle (incl. abort-multipart rules), 
  notifications, object lock, tagging, multipart, range/conditional reads,
  bucket snapshot routes (#1578), object `?pin` (#1577).
- **Storage efficiency**: gzip at rest above encryption (#1426), inline small
  files (#1462), large-object striping (#1463), cooperative server read cache
  and persistent client cache (#1466), GC pinning (#1464) with public service
  and auto-pin policy (#1577), bounded metadata search (#1465).
- **Placement & life**: placement fingerprint + epoch guard (#1438, #1520),
  opt-in CRUSH-tree placement (#1454), preferred-tier placement (#1453),
  automatic self-drain (#1450), read quorum (#1443), phi-accrual detection
  (#1459), metadata snapshots + scheduled PITR (#1457), bucket snapshots
  (#1441).
- **momofs**: directories, atomic rename, hardlinks, symlinks and extended
  attributes (#1634), S3/native visibility, streaming spool writes, and a
  node-local advisory POSIX lock manager (#1458).

## Remaining gaps

| Gap | Impact | Tracking |
|-----|--------|----------|
| Vector embeddings, ANN index, hybrid semantic search | No semantic search | #1597 |
| Content classification, PII detection, full-text inverted index | No classification/full-text | #1598 |
| Per-request consistency levels (`WithConsistency`) | Only cluster-wide read/write quorum | #1580 |
| FUSE byte-range/mmap/truncate coherence and FUSE lock wiring / distributed locks | Concurrent POSIX writers/locks not fully safe | #1596, #1583 |
| Server/S3 data-path wiring of per-tenant encryption keys | Only the storage wrapper uses per-tenant keys | #1594 |
| External secret/KMS providers | Only env/file secret providers | #1595 |
| Archive import/restore and bucket-scoped CAR export | Export-only portability | #1581 |
| GDPR erasure orchestration across replicas/backups | Manual crypto-shredding steps | #1609 |
| Per-blob CRC32C stored in `ObjectMeta` | Verifies by recompute, not compare-stored | #1575 |
| Progressive file layout descriptor + growth transitions | Inline and striped endpoints exist; no automatic layout handoff | #1579 |
| Peer replication of inline payloads | Inline blobs are node-local | #1576 |
| Merkle/incremental anti-entropy | Divergence found only by access/scrub | #1586 |
| Erasure coding Mode 4 end-to-end | Only the GF(256) codec exists | #1591 |
| Geo-stretch Mode A/B, multi-region replication | Single-region only (design in `docs/DESIGN/GEO_STRETCH_MULTISITE.md`) | #1592, #1593 |
| Physical/HSM archive tiering, ML tiering | Only storage-class metadata and preferred-tier placement | #1587, #1599 |
| Metadata WAL / continuous PITR beyond scheduled snapshots | RPO bounded by snapshot interval | #1607 |
| Persistent secondary indexes, temporal queries, CDC | Search is a bounded scan | #1584, #1600, #1585 |
| Watch/notify invalidation | No push invalidation | #1582 |
| NAT traversal / circuit relay, multi-rail, RDMA | Peers assumed directly reachable | #1626, #1588, #1642 |
