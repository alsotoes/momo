# Distributed Storage Feature Comparison: Momo vs Ceph, Lustre, ScyllaDB, IPFS

This document maps every major feature of Ceph, Lustre, ScyllaDB, and IPFS to Momo and its MomoFS layer — whether we have it, plan it, or intentionally don't target it.

## Feature Matrix

### Architecture

| Feature | Ceph | Lustre | ScyllaDB | IPFS | MomoFS | Status |
|---------|------|--------|----------|------|--------|--------|
| Masterless data path | Yes (CRUSH computed) | Partial (MDS authoritative) | Yes (P2P ring) | Yes (P2P) | Yes (CRUSH + hash ring) | **Have** |
| No dedicated metadata servers | No (MDS for CephFS) | No (MDS required) | N/A (DB) | Yes | Yes (embedded BoltDB) | **Have** |
| No coordinator/monitor daemons | No (MON quorum) | No (MDS) | Yes | Yes | Yes (P2P gossip + SWIM) | **Have** |
| Consistent hash ring | No (PG + CRUSH) | No (MDS layout) | Yes (vnodes) | No (DHT) | Yes (metadata ring) | **Have** |
| Separate data/metadata placement | Partial (PG indirection) | Yes (MDS/OST split) | No (single ring) | No | Yes (two rings) | **Have** |
| Thread-per-core architecture | No | No | Yes (Seastar) | No | No (Go goroutine M:N) | **Different** — Go scheduler achieves similar core utilization |
| Content addressing | No | No | No | Yes (CID) | Yes (SHA-256 content hash) | **Have** |
| Merkle DAG / IPLD | No | No | No | Yes | No | **Gap** — not planned (different data model) |

### Storage Model

| Feature | Ceph | Lustre | ScyllaDB | IPFS | MomoFS | Status |
|---------|------|--------|----------|------|--------|--------|
| Object storage (S3) | Yes (RGW) | No | No | No | Yes (built-in S3) | **Have** |
| Block device (RBD) | Yes | No | No | No | No | **Intentional gap** — not a target use case |
| POSIX filesystem | Yes (CephFS) | Yes (kernel) | No | Partial (FUSE read) | Yes (FUSE mount) | **Have** (FUSE, not kernel) |
| Wide-column KV | No | No | Yes (CQL) | No | No | **Intentional gap** — BoltDB KV is sufficient |
| Content-addressed blocks | No | No | No | Yes | Yes (CAS) | **Have** |
| File striping | Yes (client-side) | Yes (up to 2000 OSTs) | No | No (DAG chunking) | Yes (opt-in `[storage] large_object_stripe_size`, #1463 PR #1530; PFL transitions open #1579) | **Have** (opt-in) |
| Small file inline | No | Yes (Data-on-MDT) | N/A | No | Yes (`[storage] inline_max_size` up to 64 KiB in metadata, #1462 PR #1528; peer replication open #1576) | **Have** (opt-in) |
| Multipart upload | Yes (RGW) | No | N/A | No | Yes (S3 API) | **Have** |

### Replication & Durability

| Feature | Ceph | Lustre | ScyllaDB | IPFS | MomoFS | Status |
|---------|------|--------|----------|------|--------|--------|
| N-way replication | Yes | Via RAID/FLR | Yes | No (popularity) | Yes (Chain/Splay) | **Have** |
| Erasure coding | Yes (in-band, K+M) | Via ZFS only | No | No | Codec phase 1 (GF(256) `EncodeErasure`/`ReconstructErasure`, #1427 PR #1535); Mode 4 end-to-end open #1591 | **Partial** |
| Tunable consistency | Yes (min_size) | Yes (POSIX locks) | Yes (CL per-request) | No | Yes (cluster-wide `[consistency] read_quorum` any/quorum/all #1443 PR #1509; `[global] write_quorum`; per-request `WithConsistency` open #1580) | **Have** (cluster-wide) |
| Read repair | Yes | No | Yes | No | Yes (any-node read repairs stale replicas) | **Have** |
| Hinted handoff | No | No | Yes | No | Yes (bounded, expiring metadata hints replayed on ALIVE) | **Have** |
| Anti-entropy repair | Yes (scrub) | Yes (LFSCK) | Yes (Merkle repair) | No | Yes (at-rest scrub + self-heal rebuild) | **Have** |
| Checksums / bitrot detection | Yes (BlueStore CRC) | Yes (T10-PI/ZFS) | Yes (SSTable) | Yes (CID hash) | Yes (SHA-256 verify-on-read + scrub) | **Have** |
| Separate metadata/data RF | No (same pool) | N/A | No | N/A | Yes (independent factors) | **Have** — advantage over Ceph |
| Vector clocks | No | No | No (LWT/Paxos) | No | Yes (metadata conflict resolution + read repair) | **Have** |
| LWT (Paxos linearizable) | No | No | Yes | No | No (quorum + LWW) | **Gap** — quorum is sufficient for our use case |

### Performance

| Feature | Ceph | Lustre | ScyllaDB | IPFS | MomoFS | Status |
|---------|------|--------|----------|------|--------|--------|
| Parallel multi-node reads | Yes (striping) | Yes (OST parallel) | Yes (shard parallel) | Yes (Bitswap) | Yes (parallel range fetch) | **Have** |
| Client-side striping | Yes | Yes | No | No | Yes (server-side stripe records and reassembly, #1463 PR #1530) | **Have** (server-side) |
| RDMA / InfiniBand | Yes (msgr2 plugin) | Yes (LNet verbs) | No | No | No | **Gap** — TCP/QUIC only |
| GPU Direct Storage | No | Yes (GDS) | No | No | No | **Gap** — not a target use case |
| Connection pooling | Yes | Yes | Yes | Yes(implicit) | Planned (Phase 1) | **Planned** |
| Read caching (LRU) | Yes (page cache) | Yes (PCC) | Yes (row cache) | Yes (block cache) | Yes (two-level LRU) | **Have** |
| Write-back cache | Yes (RBD client) | Yes (page cache) | No | No | No | **Gap** — write-through for consistency (opt-in client write-back/read-ahead tracked in #1640) |
| Compression | Yes (BlueStore) | Via ZFS | Yes (per-table) | App-level | Yes (opt-in gzip at rest above encryption, #1426 PR #1507) | **Have** (opt-in) |
| Deduplication | No | No | No | Yes (CID) | Yes (content-addressed) | **Have** |
| Polymorphic replication | No | No | No | No | Yes (runtime switching) | **Have** — unique to MomoFS |
| QUIC transport | No | No | No | Yes | Yes | **Have** — unique among storage systems |
| Concurrent I/O (10K+) | Yes | Yes | Yes | Yes | Yes (goroutine-per-request) | **Have** |

### Scalability

| Feature | Ceph | Lustre | ScyllaDB | IPFS | MomoFS | Status |
|---------|------|--------|----------|------|--------|--------|
| Max nodes | 10,000+ OSDs | Thousands | Hundreds | Millions (P2P) | ~1,000 (P2P gossip) | **Have** (extendable with hierarchical gossip) |
| Max data | Exabytes | 700+ PB prod | PB | Unbounded | Unlimited (S3 backend) | **Have** |
| Elastic add/remove nodes | Yes | Yes (OST add) | Yes | Yes | Yes (ring + CRUSH) | **Have** |
| Auto-rebalancing | Yes (PG backfill) | Partial (DNE) | Yes (streaming) | No | Yes (R11 stigmergic shed/rebalance under RecoveryQoS, #1143; #1513 PR #1515) | **Have** |
| PG autoscaler / auto-sharding | Yes | No | Yes (tablets) | No | Yes (dynamic metadata shard split + verified auto-completion, #1452 PR #1517, #1519 PR #1523) | **Have** |
| Minimal data movement on resize | Yes (CRUSH) | No | Yes (vnodes) | N/A | Yes (consistent hashing: K/N) | **Have** |

### Fault Tolerance

| Feature | Ceph | Lustre | ScyllaDB | IPFS | MomoFS | Status |
|---------|------|--------|----------|------|--------|--------|
| Self-healing | Yes (PG recovery) | Partial (LFSCK) | Yes (repair+hints) | Partial (re-providers) | Planned (Phase 2) | **Planned** |
| Failure detection | Yes (heartbeat) | Yes (LNet health) | Yes (phi-accrual) | Yes (DHT) | Yes (SWIM) | **Have** |
| Graceful degradation | Yes (min_size) | Yes (failover) | Yes (quorum) | Yes | Yes (quorum reads/writes) | **Have** |
| Rack/zone awareness | Yes (CRUSH hierarchy) | No | Partial | No | Yes (CRUSH) | **Have** |
| Stretch mode (multi-DC) | Yes (Reef+) | No | Yes (DC-aware) | N/A | Design (`docs/DESIGN/GEO_STRETCH_MULTISITE.md`, #1455 PR #1534); Mode A sync stretch open #1592, Mode B async open #1593 | **Planned** |
| Watch/notify on objects | Yes | No | Yes (CDC) | No | No | **Gap** — tracked in #1582 |

### Multi-Tenancy & Security

| Feature | Ceph | Lustre | ScyllaDB | IPFS | MomoFS | Status |
|---------|------|--------|----------|------|--------|--------|
| Per-tenant auth | Yes (cephx/RGW) | Yes (Kerberos) | Yes (CQL roles) | No | Yes (Bearer/SigV4 tenant, declarative ACLs, default-deny) | **Have** (S3 gateway) |
| Per-tenant quotas | Yes | Yes (user/group) | Partial | No | Yes (bytes + logical objects, refused before the write lands) | **Have** |
| Per-tenant encryption | Yes (dmcrypt) | Yes (fscrypt) | Enterprise (TDE) | App-level | Partial (HKDF tenant keys + AES-GCM KEK wrapping; `TenantEncryptedBlobStore` with rotation #1444 PR #1521, #1445 PR #1522; server/S3 data-path wiring open #1594) | **Partial** |
| Encryption in transit | Yes (msgr2) | Yes (GSS) | Yes (TLS) | Yes (Noise) | Yes (QUIC TLS) | **Have** |
| Encryption at rest | Yes (BlueStore) | Yes (ZFS/fscrypt) | Enterprise | App-level | Yes (AES-256-GCM `EncryptedBlobStore`, every object) | **Have** |
| POSIX ACLs | Yes (CephFS) | Yes | No | No | No | **Gap** — S3 ACLs instead |
| Kerberos | Yes | Yes | Yes (LDAP) | No | No | **Gap** — could add |
| Audit log | Yes (RGW) | Yes (lctl) | Yes | No | Yes (SHA-256 hash-chained, per-tenant, bounded by `retention_days`) | **Have** |
| Per-tenant replication policy | No | No | Yes (per-KS RF) | No | No (data residency/replication policy open #1608) | **Planned** |

### Networking

| Feature | Ceph | Lustre | ScyllaDB | IPFS | MomoFS | Status |
|---------|------|--------|----------|------|--------|--------|
| TCP transport | Yes | Yes (LNet) | Yes | Yes | Yes | **Have** |
| QUIC transport | No | No | No | Yes | Yes | **Have** |
| RDMA / InfiniBand | Yes | Yes | No | No | No | **Gap** |
| Multi-region replication | Yes (RGW multisite) | No | Yes (DC-aware) | N/A (global) | Design (#1455 PR #1534); async multisite open #1593 | **Planned** |
| Chameleon routing (S3 + peer on same port) | No | No | No | No | Yes | **Have** — unique to MomoFS |
|Circuit relay / NAT traversal | No | No | No | Yes | No | **Gap** — nodes assumed reachable (tracked in #1626) |

### API & Access

| Feature | Ceph | Lustre | ScyllaDB | IPFS | MomoFS | Status |
|---------|------|--------|----------|------|--------|--------|
| S3 REST API | Yes (RGW) | No | No | No | Yes | **Have** |
| POSIX (kernel mount) | Yes (CephFS) | Yes | No | No | No | **Gap** — FUSE only |
| POSIX (FUSE) | Yes | No | No | Yes | Yes (`momofs`, go-fuse/v2) | **Have** |
| Native SDK | Yes (librados) | No | Yes (CQL drivers) | Yes | Yes (Go client) | **Have** |
| Swift API | Yes (RGW) | No | No | No | No | **Gap** — S3 only |
| DynamoDB API | No | No | Yes (Alternator) | No | No | **Intentional gap** |
| CQL query language | No | No | Yes | No | No | **Intentional gap** — KV only |
| HTTP gateway | Yes (RGW) | No | No | Yes | Yes (S3) | **Have** |
| Kubernetes CSI driver | Yes (Rook) | No | No | No | No (manifests/operator + CSI driver open #1613) | **Planned** |
| iSCSI / NVMe-oF | Yes (RBD) | No | No | No | No | **Intentional gap** |

### Data Lifecycle

| Feature | Ceph | Lustre | ScyllaDB | IPFS | MomoFS | Status |
|---------|------|--------|----------|------|--------|--------|
| Snapshots | Yes (pool/RBD/dir) | ZFS only | Yes (hard-link) | No (immutable) | Yes (metadata-only: per-bucket #1441 PR #1527, whole-store scheduled PITR #1457 PR #1529, S3 routes #1578 PR #1681, GC pins #1464/#1577; metadata WAL open #1607) | **Have** (metadata-only) |
| Tiering (hot/warm/cold) | Yes (RGW lifecycle) | Yes (HSM) | Enterprise | Filecoin | Partial (preferred-tier placement #1453 PR #1533, lifecycle storage-class transitions; physical archive/HSM #1587, ML tiering #1599) | **Partial** |
| Garbage collection | No (immutable) | No | Yes (tombstone GC) | Yes (repo gc) | Yes (refcount GC) | **Have** |
| Compaction | Yes (BlueStore RocksDB) | No | Yes (LSM) | No | No | **Have** (BoltDB B+tree, no compaction needed) |
| TTL / expiration | No | No | Yes (per-row) | No | Yes (tombstone retention) | **Have** |
| Versioning | Yes (RGW) | No | No | Yes (CIDs) | Yes (per-bucket, records replicated) | **Have** |
| Object lock / WORM | Yes (RGW) | No | No | No | Yes (GOVERNANCE/COMPLIANCE + legal hold) | **Have** |
| HSM (archive to tape/S3) | No | Yes | No | No | No | **Gap** — HSM policy engine open #1587 |
| CDC (change data capture) | No | No | Yes | No | No | **Gap** — tracked in #1585 |

### Special Features

| Feature | Ceph | Lustre | ScyllaDB | IPFS | MomoFS | Status |
|---------|------|--------|----------|------|--------|--------|
| Unified block+file+object | Yes | No | No | No | No (file+object) | **Intentional gap** — no block |
| AI!AI-ready (vector embeddings) | No | No | Yes (2026) | No | Planned (Phase 5) | **Planned** |
| Semantic search | No | No | Yes (vector) | No | Planned (Phase 5) | **Planned** |
| Content classification / PII detection | No | No | No | No | Planned (Phase 5) | **Planned** — unique |
| Intelligent tiering (ML) | No | No | No | No | Planned (Phase 5) | **Planned** — unique |
| Polymorphic replication (runtime) | No | No | No | No | Yes | **Have** — unique |
| Chameleon routing (S3+peer same port) | No | No | No | No | Yes | **Have** — unique |
| Zero external dependencies | No | No | No | No | Yes (single binary) | **Have** — unique |
| Filecoin / incentivized storage | No | No | No | Yes | No | **Intentional gap** |
| IPLD / cross-system linked data | No | No | No | Yes | No | **Intentional gap** |
| Server-side object classes (CLS) | Yes | No | No | No | No | **Gap** — could add via plugins |

---

## Summary

### Feature Coverage

Counted from the per-feature rows above (the matrix is authoritative). Rows
marked **Different** (e.g. goroutines instead of thread-per-core) count as Have.
Counts current as of 2026-12-23.

| Category | Have | Partial | Planned | Gap | Intentional Gap | Total |
|----------|------|---------|---------|-----|----------------|-------|
| Architecture | 7 | 0 | 0 | 1 | 0 | 8 |
| Storage Model | 6 | 0 | 0 | 0 | 2 | 8 |
| Replication & Durability | 8 | 1 | 0 | 1 | 0 | 10 |
| Performance | 8 | 0 | 1 | 3 | 0 | 12 |
| Scalability | 6 | 0 | 0 | 0 | 0 | 6 |
| Fault Tolerance | 3 | 0 | 2 | 1 | 0 | 6 |
| Multi-Tenancy & Security | 5 | 1 | 1 | 2 | 0 | 9 |
| Networking | 3 | 0 | 1 | 1 | 0 | 5 |
| API & Access | 4 | 0 | 1 | 2 | 3 | 10 |
| Data Lifecycle | 6 | 1 | 0 | 2 | 0 | 9 |
| Special Features | 3 | 0 | 4 | 1 | 3 | 11 |
| **Total** | **59** | **3** | **10** | **14** | **8** | **94** |

- **59 features available** (63%)
- **3 partial** — primitives exist but are not fully wired (per-tenant encryption data-path wiring #1594, erasure coding Mode 4 #1591, physical/HSM tiering #1587)
- **10 planned** in the roadmap (11%)
- **14 gaps** to consider (15%)
- **8 intentional gaps** — not target use cases (9%)

> The **Partial** rows name the honest state: the tenant key hierarchy and the
> scan-based metadata search landed, but per-tenant keys are not yet selected
> per write in the server/S3 path (#1594); the erasure-coding GF(256) codec
> exists but Mode 4 end-to-end placement/wiring is open (#1591); storage-class
> transitions and preferred-tier placement exist but a physical archive/HSM
> policy engine is open (#1587).


### Gaps Worth Closing

| Gap | Priority | Phase | Effort |
|-----|----------|-------|--------|
| Per-tenant encryption data-path wiring | High | 3 | Medium — wire the tenant wrapper into the server/S3 factory (#1594) |
| Erasure coding Mode 4 end-to-end | High | 7 | Large — placement, descriptor, repair, GC (#1591) |
| Vector embeddings + hybrid semantic search | Medium | 5 | Large — embeddings bucket + ANN index (#1597) |
| CDC via WAL / metadata WAL | Low | 6 | Medium — #1585, #1607 |
| RDMA / InfiniBand | Low | — | High — would need Go RDMA bindings (#1642) |
| Kernel POSIX client | Low | — | High — would need kernel module (#1641) |

### Gaps Not Worth Closing (Intentional)

| Gap | Why |
|-----|-----|
| Block device (RBD) | MomoFS targets object + file, not block |
| Wide-column KV / CQL | BoltDB KV is sufficient for our metadata |
| DynamoDB API | S3 API covers cloud use cases |
| iSCSI / NVMe-oF | Block storage, not our target |
| Filecoin / incentivized storage | Different paradigm |
| IPLD / cross-system linked data | Different data model |
| Unified block+file+object | Two of three (file+object) is our target |

### What MomoFS Has That None of These Have

| Feature | Description |
|---------|-------------|
| **Polymorphic replication** | Runtime replication strategy switching" |
| **Chameleon routing** | S3 clients and Momo peers on the same port simultaneously |
| **Zero external dependencies** | Single Go binary, no MON/MDS/OSD/RGW daemons |
| **QUIC transport** | Encrypted, multiplexed UDP (Ceph/Lustre are TCP-only) |
| **Parallel multi-node reads as default** | Every remote read splits across replicas (not just HPC) |
| **AI-ready architecture** | Vector embeddings, semantic search, PII detection, intelligent tiering |
| **Two independent rings** | Separate metadata (consistent hashing) and data (CRUSH) placement |


## Geo stretch / multisite (#1455)
Design approved in `docs/DESIGN/GEO_STRETCH_MULTISITE.md`: Mode A synchronous
two-zone stretch with majority/witness write floor and minority read-only; Mode
B async multisite with per-bucket/tenant RPO sync policy and bounded WAN
replication; implemented in follow-up phases, single-region default unchanged.
