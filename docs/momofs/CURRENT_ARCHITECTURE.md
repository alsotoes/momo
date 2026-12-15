# Current Database Architecture

> Updated 2026-12-15 to match the implemented R2/R6/R8/R10 system. See
> [`docs/ARCHITECTURE.md`](../ARCHITECTURE.md) §4f–§4m for the authoritative
> behavior; this document summarizes where state lives.

## 1. Metadata Storage

### 1.1 Local BoltDB databases

Each node keeps local embedded BoltDB files under its data directory:

| Database | File | Owner | Scope |
|----------|------|-------|-------|
| Metadata DB | `<dataDir>/momo.db` | `CASStore` | Node-local fast path; replicated metadata catalog may also hold shard replicas when enabled |
| Key registry | `<dataDir>/keys.db` | `KeyRegistry` | Local key versions/status (`src/common/` R9) |
| Raw allocation DB | `<dataDir>/raw_alloc.db` | `RawBlobStore` | Local only, raw backend only |

### 1.2 `momo.db` buckets (`src/storage/storage.go`)

The store creates the buckets needed by the enabled features:

- Core CAS: `objects` (content hash → metadata), `namespace` (full virtual path → hash), `paths`, `modtimes`, `tombstones`.
- Integrity/lifecycle: `quarantine` (R2), `versioning`, `object_versions`, `lifecycle`, `object_lock`, `object_lock_state`, `notification`.
- Tenancy/audit: `tenant_meta`, `tenant_usage`, `acl`, `audit_log`, `audit_meta`.
- S3 metadata: `s3meta` (content type, user metadata, tags).
- Metadata HA: `metadata_hints` (R6 v2 hinted handoff).

`raw_alloc` in `raw_alloc.db` maps raw-blob hashes to `[offset, length]`; deleted
raw space is not yet reclaimed (see #1460).

### 1.3 Distributed metadata catalog (R6 v2)

When `[momofs] enabled = true` and `metadata_replication > 1`, namespace and
metadata writes use the distributed catalog (`src/p2p/metadata_ring.go`,
`src/p2p/metadata_rpc.go`):

- **Placement**: 256 shards over a 150-vnode-per-node consistent hash ring;
  every node computes shard owners from the cluster map — no coordinator.
- **Writes**: `PutMetadata`/`DeleteMetadata` fan out to shard replicas and ack
  at `W = M/2 + 1` (configurable `metadata_quorum`); partial success fails with
  `EIO` so the idempotent retry advances the vector clock.
- **Reads**: any replica may answer; dominating vector clock wins, concurrent
  clocks break deterministically (modtime, then hash) with an audit log, stale
  replicas are repaired, and tombstoned names are never resurrected.
- **Hints**: missed replica writes/deletes are kept in `metadata_hints`
  (bounded/expiring) and replayed when peers recover (#1142).
- **Version records**: `MsgReplicateVersion` follows the object's data replica
  set (#1233).
- **Backup/restore**: `momo backup`/`restore` wraps BoltDB snapshot I/O;
  scheduled snapshots/PITR/restore verification are tracked by #1457.

With metadata replication disabled each node keeps metadata local (single-node
behavior unchanged).

## 2. Data Placement and Shared State

CRUSH-lite (`src/common/crush.go`) deterministically places blobs with failure
domains (R1) and capacity weights/drain controls; no central location registry
is required. R11 probes live holders via `HasBlob` and migrates/drops replicas;
R2 rebuild restores verified survivors; R3 enforces write durability mode.

| Mechanism | What is shared | How |
|-----------|----------------|-----|
| Data placement | Which nodes own each blob | Deterministic CRUSH-lite from hash + cluster map (R1); R11 live holder probing |
| Replication | Blob bytes (None/Chain/Splay/Primary-Splay) | Server-side forwarding / client replication |
| Distributed metadata | Namespace/metadata records (when enabled) | Sharded quorum writes, vector clocks, read repair, hints |
| P2P membership | SWIM alive/suspect/dead, lease election | Gossip over the P2P port |
| Listing | Global S3 list | Scatter-gather `GlobalList` fallback when no shard-scoped path |

## 3. Remaining Architecture Gaps

| Gap | Impact | Tracking |
|-----|--------|----------|
| No metadata WAL/scheduled PITR | Snapshot recovery is manual; no verified restore drill | #1457 |
| Metadata shard count fixed at 256 | Scale ceiling for metadata ownership | #1452 |
| No cross-replica metadata/data anti-entropy | Silent divergence is only repaired on access/scrub | #1440 |
| No global placement identity/fingerprint | Mixed configs can compute different placements silently | #1438 |
| FUSE mmap/byte-range/POSIX locks | Concurrent POSIX clients not fully coherent | #1458 |
| Per-tenant key wiring and rotation | Encryption keys are node-wide; rotation refused | #1444, #1445 |
| Raw backend space not reclaimed | Deleted blobs fragment the device | #1460 |
| No physical tiering/compression/EC yet | Capacity/efficiency opportunities | #1426, #1427, #1453 |
| No portable export archive/erasure workflow | GDPR portability/erasure needs manual work | #1461 |
