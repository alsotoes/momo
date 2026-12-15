# Implementation Roadmap, BoltDB Evolution & SPOF Checklist

> **Status (updated 2026-12-15)**: The momofs CAS inode/metadata layer and FUSE
> transport are implemented (`openspec/changes/r4-momofs/`, #932 → #963), as are
> R2 scrub/rebuild, R6 v2 distributed metadata, R8 tenancy/audit, R10 S3 breadth
> and R11 rebalance. See `docs/ARCHITECTURE.md` §4f–§4m for the implemented
> baseline and #1426–#1461 for planned work.

## 12. Implementation Roadmap

### Phase 1: Foundation (implemented)
- [x] Metadata partitioning via consistent hashing (R6 v2, 256 shards)
- [x] Metadata replication (separate from data replication, quorum writes)
- [x] Vector clocks for metadata versioning + read repair
- [ ] Merkle tree for replica divergence detection — tracked by #1440
- [ ] Inline small files (Data-on-MDT) — draft spec only
  (`openspec/changes/inline-small-files-v1/spec.md`); not implemented
- [ ] Object pinning — draft spec only
  (`openspec/changes/object-pinning-v1/spec.md`); reconcile with R10 Object Lock
  before implementation

### Phase 2: Self-Healing
- [x] Integrity scrub (R2; `src/storage/integrity.go`)
- [x] Quarantine + verified degraded reads + rebuild (`src/storage/rebuild.go`)
- [x] Repair worker path for missing/corrupt replicas
- [ ] Shallow/deep scrub split and cross-replica anti-entropy — #1440
- [ ] Unified throttled background recovery (scrub/rebuild/rebalance/EC) — #1439
- [ ] Raw backend space reclamation — #1460
- [ ] FUSE POSIX byte-range/mmap/locks and scrub coexistence — #1458

### Phase 3: Multi-Tenancy
- [x] Declarative tenant model, tenant credentials, per-tenant auth
- [x] Tenant-aware metadata/quota/audit buckets (`tenant_*`, `acl`, `audit_log`)
- [x] Per-tenant quotas (enforced pre-write) and hash-chained audit log
- [ ] Per-tenant encryption key wiring — #1444
- [ ] Rotation + external secret providers — #1445
- [ ] Portable export / verifiable erasure — #1461

### Phase 4: GDPR
- [x] Object lock/retention/legal hold (R10) and audit trail (R8)
- [ ] Right to erasure orchestration/crypto-shredding across replicas/backups — #1461
- [ ] Data residency/region-pinning placement — part of #1455
- [ ] Right to portability export archive — #1461

### Phase 5: AI-Ready
- [ ] Vector embeddings, semantic search, content classification — design only
  (`docs/momofs/AI_SEARCH.md`); not scheduled

### Phase 6: Fast Search & Recovery
- [ ] Metadata search/filtering and secondary indexes — candidate (design only)
- [ ] Write-ahead log / scheduled PITR — #1457
- [ ] Merkle/incremental sync and prioritized parallel recovery — #1440/#1439

### Phase 7: Erasure Coding
- [ ] Reed-Solomon mode 4 and shard lifecycle — #1427

### Phase 8: Scale
- [ ] Access-driven physical tiering and capability tags — #1453
- [ ] Cluster expansion / shard splitting — #1452
- [ ] Cluster contraction / auto-drain — #1450
- [ ] Cross-cluster/geo replication — #1455

---

## 13. BoltDB Evolution Summary

Current `momo.db` buckets are defined in `src/storage/storage.go`: core CAS
(`objects`, `namespace`, `paths`, `modtimes`, `tombstones`), integrity/S3
metadata (`quarantine`, `s3meta`, versioning/lifecycle/lock/notification),
tenancy/audit (`tenant_meta`, `tenant_usage`, `acl`, `audit_log`, `audit_meta`),
and metadata hints (`metadata_hints`). `raw_alloc.db` is local to the raw
backend. Distributed metadata shards and vector clocks replicate through the
R6 catalog; future buckets are tracked by their feature issues above.

## 14. No Single Point of Failure Checklist

| Requirement | Current | Remaining gap |
|-------------|---------|---------------|
| No metadata server | Sharded BoltDB catalog + consistent hash ring (R6 v2) | Scale/split ceiling #1452; anti-entropy #1440 |
| No coordinator | CRUSH-lite data placement; shard ring metadata placement | Placement fingerprint #1438 |
| No master node | P2P SWIM membership + lease election | Phi-accrual evaluation #1459 |
| No shared storage requirement | Local/blob backends per node | — |
| No external dependency for metadata | Embedded BoltDB + local key registry | External providers #1445 |
| Tolerates node failure | Data replication + R2 rebuild + metadata quorum | Shallow/deep anti-entropy #1440 |
| Tolerates network partition | Lease quorum; split-brain-safe coordination | Geo/stretch design #1455 |
| Tolerates disk failure | Checksums, quarantine, rebuild, failure domains (R1/R2) | Raw compaction #1460; FUSE locks #1458 |

## References

- [ARCHITECTURE.md](ARCHITECTURE.md) — implemented subsystem architecture (authoritative)
- [CURRENT_ARCHITECTURE.md](CURRENT_ARCHITECTURE.md) — storage layout and buckets
- [LIMITATIONS.md](LIMITATIONS.md) — remaining gaps and tracking issues
- [../ARCHITECTURE.md](../ARCHITECTURE.md) — current Momo system architecture
- [IMPLEMENTATION.md](IMPLEMENTATION.md) — original design baseline (see status banner)
