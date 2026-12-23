# Implementation Roadmap, BoltDB Evolution & SPOF Checklist

> **Status (updated 2026-12-23)**: The momofs CAS inode/metadata layer and FUSE
> transport are implemented (`openspec/changes/r4-momofs/`, #932 → #963), as are
> R2 scrub/rebuild, R6 v2 distributed metadata, R8 tenancy/audit, R10 S3 breadth
> and R11 rebalance. The 2026-12 hardening/adaptive wave (#1426–#1466) is
> shipped except for the items that remain open as #1575–#1643; each entry below
> links its artifact or its open tracking issue. See `docs/ARCHITECTURE.md`
> §4f–§4m for the implemented baseline.

## 12. Implementation Roadmap

### Phase 1: Foundation (implemented)
- [x] Metadata partitioning via consistent hashing (R6 v2, 256 shards)
- [x] Metadata replication (separate from data replication, quorum writes)
- [x] Vector clocks for metadata versioning + read repair
- [ ] Merkle tree for replica divergence detection — open as #1586
- [x] Inline small files (Data-on-MDT) — #1462 (PR #1528); peer replication open as #1576
- [x] Object pinning (GC pinning reconciled with R10 Object Lock) — #1464 (PR #1511); public surface and policy #1577 (PR #1682)
- [x] Large-object striping — #1463 (PR #1530); progressive-layout transitions open as #1579

### Phase 2: Self-Healing
- [x] Integrity scrub (R2; `src/storage/integrity.go`) with shallow/deep split — #1440 (PR #1531)
- [x] Quarantine + verified degraded reads + rebuild (`src/storage/rebuild.go`)
- [x] Repair worker path for missing/corrupt replicas
- [ ] Cross-replica shallow/deep anti-entropy — open as #1586
- [x] Unified throttled background recovery (scrub/rebuild/rebalance/EC seam) — #1439 (PRs #1510, #1514, #1515)
- [x] Raw backend space reclamation — #1460 (PR #1516; free-list reuse, no online rewrite compaction)
- [ ] FUSE POSIX byte-range/mmap/truncate coherence — open as #1596; FUSE lock wiring and distributed locks — #1583 (local lock manager phase 1 shipped in #1458, PR #1536)

### Phase 3: Multi-Tenancy
- [x] Declarative tenant model, tenant credentials, per-tenant auth
- [x] Tenant-aware metadata/quota/audit buckets (`tenant_*`, `acl`, `audit_log`)
- [x] Per-tenant quotas (enforced pre-write) and hash-chained audit log
- [x] Per-tenant at-rest encryption wrapper — #1444 (PR #1521); server/S3 data-path wiring open as #1594
- [x] Key rotation in the data path — #1445 (PR #1522); external secret/KMS providers open as #1595
- [x] Portable export / verifiable erasure — #1461 (PR #1532); archive import/CAR export open as #1581

### Phase 4: GDPR
- [x] Object lock/retention/legal hold (R10) and audit trail (R8)
- [ ] Right to erasure orchestration/crypto-shredding across replicas/backups — open as #1609
- [ ] Data residency/region-pinning placement — open as #1608 (geo design in #1455, PR #1534)
- [x] Right to portability export archive (export + verified erase) — #1461 (PR #1532); import open as #1581

### Phase 5: AI-Ready
- [ ] Vector embeddings, semantic search — design in `docs/momofs/AI_SEARCH.md`; tracked as #1597
- [ ] Content classification, PII detection, full-text index — tracked as #1598

### Phase 6: Fast Search & Recovery
- [x] Metadata search/filtering — #1465 (PR #1525, bounded scan); persistent secondary indexes open as #1584
- [x] Metadata snapshots and scheduled PITR — #1457 (PR #1529); bucket snapshots #1441 (PR #1527), S3 routes #1578 (PR #1681); metadata WAL open as #1607
- [ ] Merkle/incremental sync — open as #1586 (prioritized recovery ships via RecoveryQoS #1439)

### Phase 7: Erasure Coding
- [x] Reed-Solomon GF(256) codec phase 1 — #1427 (PR #1535)
- [ ] Mode 4 end-to-end (placement, descriptor, write/read/repair, GC, S3 wiring) — open as #1591

### Phase 8: Scale
- [x] Preferred-tier placement — #1453 (PR #1533); physical archive/HSM policy engine open as #1587; ML tiering open as #1599
- [x] Cluster expansion / shard splitting — #1452 (PR #1517) and verified auto-completion #1519 (PR #1523)
- [x] Cluster contraction / auto-drain — #1450 (PR #1508)
- [ ] Cross-cluster/geo replication — design #1455 (PR #1534); Mode A stretch #1592 and Mode B async #1593 open
- [x] Cooperative peer cache and persistent client cache — #1466 (PR #1506)

---

## 13. BoltDB Evolution Summary

Current `momo.db` buckets are defined in `src/storage/storage.go` (and feature
files): core CAS (`objects`, `namespace`, `paths`, `modtimes`, `tombstones`),
integrity/S3 metadata (`quarantine`, `s3meta`, `inline_blobs`,
`object_stripes`, versioning `versioning`/`object_versions`, `lifecycle`,
`notification`, `object_lock`/`object_lock_state`), tenancy/audit
(`tenant_meta`, `tenant_usage`, `acl`, `audit_log`, `audit_meta`), GC/backup
(`pins`, `bucket_snapshots`, `bucket_snapshot_items`), and metadata hints
(`metadata_hints`). `raw_alloc.db` (with `raw_free`) is local to the raw
backend; the volume/stripe metadata lives alongside its data. Distributed
metadata shards and vector clocks replicate through the R6 catalog; future
buckets are tracked by their open feature issues above.

## 14. No Single Point of Failure Checklist

| Requirement | Current | Remaining gap |
|-------------|---------|---------------|
| No metadata server | Sharded BoltDB catalog + consistent hash ring (R6 v2), dynamic split (#1452/#1519) | Cross-replica anti-entropy #1586 |
| No coordinator | CRUSH-lite data placement; shard ring metadata placement | Placement fingerprint + epoch shipped (#1438/#1520); opt-in CRUSH tree (#1454) |
| No master node | P2P SWIM membership + lease election, phi-accrual opt-in (#1459) | NAT traversal / circuit relay #1626 |
| No shared storage requirement | Local/blob backends per node | — |
| No external dependency for metadata | Embedded BoltDB + local key registry | External KMS/secret providers #1595 |
| Tolerates node failure | Data replication + R2 rebuild + metadata quorum + hinted handoff (#1446) | Shallow/deep anti-entropy #1586 |
| Tolerates network partition | Lease quorum; split-brain-safe coordination; auto-drain (#1450) | Geo/stretch Mode A/B #1592/#1593 (design #1455) |
| Tolerates disk failure | Checksums, quarantine, rebuild, failure domains (R1/R2), raw reclaim (#1460), pinning (#1464/#1577) | FUSE coherence/locks #1596, #1583 |

## References

- [ARCHITECTURE.md](ARCHITECTURE.md) — implemented subsystem architecture (authoritative)
- [CURRENT_ARCHITECTURE.md](CURRENT_ARCHITECTURE.md) — storage layout and buckets
- [LIMITATIONS.md](LIMITATIONS.md) — remaining gaps and tracking issues
- [../ARCHITECTURE.md](../ARCHITECTURE.md) — current Momo system architecture
- [IMPLEMENTATION.md](IMPLEMENTATION.md) — original design baseline (see status banner)
