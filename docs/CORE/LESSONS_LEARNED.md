# Architectural Lessons Learned: Patterns to Adopt from Ceph, Lustre, ScyllaDB, IPFS

This document identifies specific architectural features and design patterns from mature distributed systems that Momo has adopted or plans to adopt, organized by origin system. Each item carries a status line linking the artifact that implemented it (issue/PR/OpenSpec/ADR) or the tracking issue for remaining work.

Status legend: ✅ Implemented · 🟡 Partial (tracking issue linked) · ⬜ Missing (tracking issue linked)

---

## From Ceph

### 1. Per-Blob Checksums (BlueStore) — HIGH priority

Ceph's BlueStore stores a CRC32C checksum per blob and validates it on every read. This catches silent bitrot at the storage layer, before the client sees corrupt data.

**Status**: 🟡 Partial — `[storage] verify_on_read` SHA-256-verifies blobs at read EOF and volume needles carry CRC32C, but `ObjectMeta` stores no checksum field, so verification is recompute-per-read rather than compare-stored-CRC. Remaining work tracked in #1575.

**What Momo should do**: Extend `ObjectMeta` with a checksum field. Validate on every `GetBlob`. Mismatch → log, mark replica corrupt, failover to another replica.

```go
type ObjectMeta struct {
    Size      int64
    RefCount  int64
    DeletedAt int64
    Checksum  uint32  // CRC32C of blob content
}
```

### 2. Throttled Background Recovery — MEDIUM priority

Ceph throttles PG backfill (`osd_max_backfills`) to limit client impact during recovery. Recovery runs in the background without degrading foreground I/O.

**Status**: ✅ Implemented — one shared `RecoveryQoS` scheduler governs scrub, rebuild and rebalance with per-class ops/bytes buckets and a foreground latency hysteresis (#1439, PR #1510; store-close cancellation #1512, PR #1514; rebalance wiring #1513, PR #1515; ADRs 0157/0158).

**Original sketch** (superseded by the shared scheduler):

```toml
[recovery_qos]
ops_per_sec = 50
bytes_per_sec = 52428800
disk_pause_percent = 0
```

### 3. Snapshots (Per-Bucket) — MEDIUM priority

Ceph supports per-pool, per-RBD-image, and per-directory snapshots with copy-on-write.

**Status**: ✅ Implemented — metadata-only bucket snapshots with restore (#1441, PR #1527, OpenSpec `bucket-snapshots-v1`) and whole-store metadata snapshots with verification, retention and scheduled PITR (#1457, PR #1529, OpenSpec `metadata-snapshots-v1`). S3/HTTP route exposure is tracked in #1578.

**Original sketch** (content-addressing made this cheap — a snapshot is just saved namespace pointers, no blob copy):

```
Snapshot "backup-2026-01" of bucket "photos":
  → Save all namespace entries under the snapshot id
  → Restore: swap namespace entries back
```

### 4. Object Versioning — MEDIUM priority

Ceph RGW supports object versioning — each PUT creates a new version, old versions retained in a version bucket.

**Status**: ✅ Implemented — S3 bucket versioning (#1181, PR #1180), S3 Object Lock (WORM) with retention and legal-hold subresources (#1228, PR #1225, #1234/PR #938-era APIs), and version-record replication across nodes (#1233, PR #1238).

Since blobs are content-addressed (immutable), versioning is natural: each PUT to a versioned bucket keeps the old hash in a version chain; DELETE writes a tombstone while versions are retained; restore repoints the namespace entry.

### 5. Watch/Notify on Objects — LOW priority

Ceph supports watch/notify — clients subscribe to object changes and get notified. Useful for distributed coordination and cache invalidation.

**Status**: ⬜ Missing — no metadata watch/notify invalidation exists. Tracked in #1582.

**What Momo should do**: P2P-based watch/notify. When metadata changes on a shard owner, notify all nodes that have cached that metadata to invalidate their cache entries. This solves the stale cache problem without short TTLs.

### 6. PG Autoscaler (Auto-Sharding) — LOW priority

Ceph dynamically adjusts PG count per pool as data grows. Momo previously had a fixed shard count (256, configurable).

**Status**: ✅ Implemented — dynamic metadata shard splitting with a versioned split lifecycle and migration union reads (#1452, PR #1527-era; OpenSpec `metadata-shard-split-v1`), plus bounded migration verification and operator-triggered or automatic completion (#1519, PR #1523, OpenSpec `shard-split-autocomplete-v1`).

---

## From Lustre

### 7. Inline Small Files (Data-on-MDT) — HIGH priority

Lustre stores small files inline in the metadata server (on fast flash). This eliminates a separate data lookup for small files — massive latency win.

**Status**: 🟡 Partial (mostly done) — `[storage] inline_max_size` (0-65536) spools payloads inline in the metadata bucket, written in the same bbolt transaction as the record, with a composition guard under encryption/gzip wrappers and legacy read fallback (#1462, PR #1528, OpenSpec `inline-small-files-v1`). Remaining: peer replication of inline payloads, tracked in #1576.

**Original sketch**:

```
Read path for small file (1KB):
  Current:  BoltDB lookup (0.1ms) → BlobStore read (0.5ms) = 0.6ms
  With DoM: BoltDB lookup (0.1ms) → done. Data is in the metadata. = 0.1ms
```

### 8. Progressive File Layout (PFL) — MEDIUM priority

Lustre's PFL changes file layout by offset region: small file → inline on MDT, growing → striped across OSTs. The layout evolves automatically as the file grows.

**Status**: 🟡 Partial — the two endpoints exist: inline small files (#1462, PR #1528) and opt-in large-object striping (`[storage] large_object_stripe_size`, #1463, PR #1530, OpenSpec `large-object-striping-v1`). Missing: a layout descriptor with automatic growth transitions between layouts, tracked in #1579.

```
File grows: 0 → 4KB (inline) → 4KB-64MB (single blob) → 64MB+ (striped)
  Each transition transparent — metadata records the layout.
```

### 9. LDLM (Distributed Lock Manager) — MEDIUM priority

Lustre uses LDLM for coherent concurrent read/write with POSIX semantics. Extent locks allow multiple readers but exclusive writers per byte range.

**Status**: 🟡 Partial — node-local advisory POSIX locks (shared/exclusive byte-range, owner tracking, lease expiry) shipped as phase 1 (#1458, PR #1536, OpenSpec `momofs-posix-coherence-v1`). FUSE wiring and lease-based distributed (cross-node) locks are tracked in #1583.

**What Momo should do**: Wire the local lock manager into the FUSE data path; for cross-node coherence, lock via lease consensus at the file level, with renewal for long operations.

### 10. Persistent Client Cache (PCC) — MEDIUM priority

Lustre's PCC uses client-side NVMe/NVRAM as a persistent cache that stays in the global namespace. Files cached locally survive client restarts.

**Status**: ✅ Implemented — per-tenant persistent client cache with atomic temp+rename writes, hash validation, TTL, oldest-mtime eviction and stats (#1466, PR #1506, OpenSpec `cooperative-cache-v1`).

```
Client cache hierarchy:
  1. Memory read cache (volatile) — [cache] server side / in-memory client
  2. Local disk persistent cache (survives restart) — [client_cache]
  3. Remote cluster (slowest, always available)
```

### 11. LNet Multi-Rail — LOW priority

Lustre bonds multiple NICs for aggregate bandwidth and network health. If one NIC fails, traffic continues on others.

**Status**: ⬜ Missing — no multi-interface traffic distribution exists. Tracked in #1588.

**What Momo should do**: Support multiple network interfaces per node; QUIC connections can bond multiple paths. Ensure the connection pool distributes across interfaces.

### 12. HSM (Hierarchical Storage Management) — LOW priority

Lustre's HSM provides policy-driven tiering to/from archive (tape, S3, another FS). More sophisticated than simple hot/warm/cold tiering.

**Status**: 🟡 Partial — S3 lifecycle expiration and `TransitionDays` tiering exist, and preferred-tier placement shipped (#1453, PR #1533, OpenSpec `adaptive-tiering-v1`). Missing: a policy engine with archive/restore lifecycle. Tracked in #1587.

---

## From ScyllaDB

### 13. Hinted Handoff — HIGH priority

ScyllaDB stores writes to down replicas as "hints" on the coordinator. When the replica recovers, hints are replayed. This ensures writes succeed even during partial failures, without losing data.

**Status**: ✅ Implemented — metadata hints with TTL and per-peer cap, immediate replay on ALIVE transition, and a configurable bounded replay sweep (`[momofs] metadata_hint_replay_seconds`, default 300) with per-peer serialization (#1446, PR #1496, OpenSpec `metadata-hint-replay-v1`).

```
Write "foo.txt" → metadata replicas [A, B, G]
  Node A: write ✓
  Node B: write ✓ (quorum met)
  Node G: DOWN → store hint on Node A

  Later, Node G recovers:
  Node A replays hint to Node G → hint deleted
```

### 14. Per-Request Tunable Consistency — MEDIUM priority

ScyllaDB allows each read/write to specify consistency level (ONE, QUORUM, ALL, LOCAL_QUORUM).

**Status**: 🟡 Partial — cluster-wide `[consistency] read_quorum` (any/quorum/all, default any) and `[global] write_quorum` exist (#1443, PR #1509, OpenSpec `read-consistency-v1`). Per-request overrides via context (`WithConsistency`) are tracked in #1580.

```go
type ConsistencyLevel int
const (
    ONE ConsistencyLevel = iota
    QUORUM
    ALL
)
ctx = WithConsistency(ctx, ALL)
store.Get(ctx, "critical-file.dat")
```

### 15. Phi-Accrual Failure Detector — MEDIUM priority

ScyllaDB uses phi-accrual failure detection (from Cassandra) — an adaptive, statistical approach that adjusts suspicion level based on heartbeat arrival time distribution.

**Status**: ✅ Implemented — opt-in phi-accrual detector layered on SWIM: `[p2p] phi_accrual_mode` off/warn/enforce, bounded per-peer ring window, hysteresis latch, and label-bounded telemetry (#1459, PR #1501, OpenSpec `phi-failure-detector-v1`, ADR 0135). The existing timeout path remains authoritative.

### 16. Materialized Views — LOW priority

ScyllaDB maintains materialized views — pre-computed secondary indexes updated on every write. Enables fast queries without full scans.

**Status**: 🟡 Partial — bounded, deterministic filtered metadata search (`SearchMetadata`: prefix/suffix/hash/size/time/limit) shipped (#1465, PR #1525, OpenSpec `metadata-search-v1`), but it is a scan, not a persistent index. Persistent secondary indexes are tracked in #1584.

### 17. CDC (Change Data Capture) — LOW priority

ScyllaDB's CDC streams every write to external systems (Kafka, etc.) per-shard. Enables event-driven architectures.

**Status**: ⬜ Missing — no bounded change-data-capture stream exists. Tracked in #1585.

---

## From IPFS

### 18. Pinning as First-Class Concept — HIGH priority

IPFS uses pinning to protect content from garbage collection. Pinned content is never evicted, even if refcount drops to zero. This is critical for compliance, legal holds, and "important" data.

**Status**: 🟡 Partial — storage-internal pin API (`Pin`/`Unpin`/`IsPinned`/`PinInfo` with audit record and expiry); GC and orphan deletion skip actively pinned blobs (#1464, PR #1511, OpenSpec `object-pinning-v1`, ADR 0138). Missing: public S3/admin surface and per-bucket/tenant pin policies, tracked in #1577.

```
Use cases:
  - Legal hold: pin object → survives Delete, survives GC
  - System data: pin bucket metadata, cluster config
  - Compliance: pin all objects in a regulated tenant
  - Cache warming: pin hot objects on edge nodes
```

### 19. Cooperative Caching — MEDIUM priority

IPFS's Bitswap protocol has cooperative caching — peers cache blocks they fetch and serve them to other peers.

**Status**: ✅ Implemented — bounded verified server read cache plus gossip cache advertisement (`MsgCache`, at most 8 hashes), and load-aware read redirection prefers peers that advertise the hash (#1466, PR #1506, OpenSpec `cooperative-cache-v1`).

```
Node D fetches blob from Node 13 (cached copy, memory read)
  → cached hashes advertised via gossip
  → reduces load on original replicas
```

### 20. CAR Files (Portable Archive) — MEDIUM priority

IPFS's CAR files serialize a set of content-addressed blocks into a single portable file. Used for backup, export, and sneakernet transfer.

**Status**: 🟡 Partial — bounded portable tenant export (1000 objects / 16 MiB, sha256 per object) with tamper-rejecting verify, tenant erase and residual verification (#1461, PR #1532, OpenSpec `tenant-export-erasure-v1`). Missing: archive import/restore and bucket-scoped CAR export, tracked in #1581.

Useful for: backup/restore, cluster migration, sneakernet, GDPR data portability (Article 20).

### 21. Graphsync (Efficient DAG Sync) — LOW priority

IPFS's Graphsync only fetches missing blocks when syncing a DAG. If two nodes have most of a dataset, only the missing blocks are transferred.

**Status**: ⬜ Missing — no Merkle-root incremental anti-entropy sync exists. Tracked in #1586.

**What Momo should do**: Compare Merkle roots per shard; transfer only divergent entries. This validates the incremental-sync design for node rejoin.

### 22. IPNS (Mutable Names for Immutable Content) — LOW priority

IPNS uses mutable names that point to immutable content. Updating a name publishes a new CID. This enables versioning without copying.

**Status**: 🟡 Partial — the namespace bucket already provides `name → hash` with atomic repointing. A first-class pointer/history API (`SetPointer`/`GetPointer`/`History`) is tracked in #1589.

---

## Status Summary

### Implemented

| # | Feature | From | Artifact |
|---|---------|------|----------|
| 2 | Throttled background recovery (RecoveryQoS) | Ceph | #1439/#1512/#1513 · PRs #1510/#1514/#1515 |
| 3 | Per-bucket + whole-store snapshots | Ceph | #1441/#1457 · PRs #1527/#1529 |
| 4 | Object versioning + Object Lock | Ceph | #1181/#1228/#1233 · PRs #1180/#1225/#1238 |
| 6 | Metadata shard auto-split | Ceph | #1452/#1519 · PRs #1517/#1523 |
| 10 | Persistent client cache | Lustre | #1466 · PR #1506 |
| 13 | Hinted handoff | ScyllaDB | #1446 · PR #1496 |
| 15 | Phi-accrual failure detector | ScyllaDB | #1459 · PR #1501 |
| 19 | Cooperative caching | IPFS | #1466 · PR #1506 |

### In progress (partial, tracking issues open)

| # | Feature | From | Done | Remaining |
|---|---------|------|------|-----------|
| 1 | Per-blob checksums | Ceph | verify_on_read, needle CRC32C | stored checksum in ObjectMeta — #1575 |
| 7 | Inline small files | Lustre | #1462 · PR #1528 | peer replication of inline payloads — #1576 |
| 8 | Progressive file layout | Lustre | #1462, #1463 · PRs #1528/#1530 | layout descriptor + growth transitions — #1579 |
| 9 | Distributed lock manager | Lustre | local locks #1458 · PR #1536 | FUSE wiring + distributed leases — #1583 |
| 12 | HSM policy engine | Lustre | lifecycle transition, tiering #1453 · PR #1533 | archive/restore policy engine — #1587 |
| 14 | Per-request consistency | ScyllaDB | global read/write quorum #1443 · PR #1509 | per-request levels — #1580 |
| 16 | Secondary indexes | ScyllaDB | filtered scan #1465 · PR #1525 | persistent indexes — #1584 |
| 18 | Pinning | IPFS | storage-internal pins #1464 · PR #1511 | public API + policies — #1577 |
| 20 | Portable archives | IPFS | tenant export/erase #1461 · PR #1532 | import/restore + CAR — #1581 |
| 22 | Mutable names | IPFS | namespace repointing | pointer/history API — #1589 |

### Missing (tracking issues open)

| # | Feature | From | Tracking |
|---|---------|------|----------|
| 5 | Watch/notify invalidation | Ceph | #1582 |
| 11 | Multi-rail networking | Lustre | #1588 |
| 17 | CDC stream | ScyllaDB | #1585 |
| 21 | Merkle incremental sync | IPFS | #1586 |

### Not Worth Implementing

| Feature | From | Why |
|---------|------|-----|
| RDMA / InfiniBand | Ceph, Lustre | Niche HPC interconnect; TCP/QUIC sufficient for most deployments (revisit candidate: #1642) |
| GPU Direct Storage | Lustre | Very niche; not our target |
| Kernel POSIX client | Ceph, Lustre | Would need kernel module (C); FUSE is sufficient (revisit candidate: #1641) |
| Seastar thread-per-core | ScyllaDB | Go's goroutine M:N scheduler achieves similar utilization |
| LWT (Paxos per key) | ScyllaDB | Quorum + LWW is sufficient; Paxos adds 2-3× write latency |
| Filecoin / incentivized storage | IPFS | Different paradigm (economic incentives) |
| IPLD / cross-system DAG | IPFS | Different data model; our CAS is simpler |
| Block device (RBD) | Ceph | Intentional — we target object + file, not block |
| Wide-column / CQL | ScyllaDB | BoltDB KV is sufficient for our metadata |
