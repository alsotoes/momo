# Fast Recovery, Erasure Coding & Directory Operations

> Updated 2026-12-15. Metadata replication, hints, read repair, backup/restore,
> momofs directory operations, and FUSE transport are implemented. WAL/PITR,
> erasure coding, and Merkle incremental sync remain tracked work.

## 9. Fast Recovery

### 9.1 Current State

- **Metadata durability**: R6 v2 quorum metadata writes, vector clocks, read
  repair, hinted handoff, and version-record replication (`src/p2p/`).
- **Backup/restore**: manual `momo backup`/`restore` wraps BoltDB snapshot I/O
  (`src/storage/storage.go`, `src/momo.go`); no scheduled snapshot scheduler,
  retention policy, WAL, or verified PITR drill yet (#1457).
- **Data recovery**: R2 degraded reads and verified rebuild restore missing or
  quarantined blobs from survivors.
- **Incremental sync**: hinted metadata replay exists; Merkle-based divergence
  detection/incremental metadata sync is part of #1440.
- **Restart**: node restarts reopen local BoltDB/raw alloc state and resume
  persisted mode/adaptive state (`docs/ARCHITECTURE.md` §7b).

### 9.2 Target Work

- **Scheduled snapshots + PITR + restore verification**: #1457.
- **Merkle/anti-entropy incremental sync**: #1440.
- **Prioritized parallel recovery** and bounded rate shaping: #1439.
- **WAL** remains an open design question in #1457; add only if snapshots +
  verification are insufficient for the required RPO.

## 10. Erasure Coding

### 10.1 Current State

- Only full-replica modes are implemented: None, Chain, Splay, Primary-Splay.
- Erasure coding is specified as **mode 4** in
  `openspec/changes/erasure-coding-v1/` (issue #1427), not mode 3. It is not
  implemented yet; it depends on placement identity (#1438), recovery QoS
  (#1439), and invariants in that spec.

### 10.2 Target

- Reed-Solomon `(k, m)` shards placed across failure domains using CRUSH-lite
  rules; any `k` verified shards reconstruct; read/write quorum semantics
  documented (K read; K/K+1 write rules) in #1427.
- Shard lifecycle integrated with scrub/GC/rebuild/version records, bounded
  repair via #1439, and explicit mixed-mode compatibility floor.

## 11. Cluster-Wide List and Directory Operations

### 11.1 Current State

- S3 `ListObjectsV2` supports prefix/delimiter/pagination, and `GlobalList`
  scatter-gather merges peer listings when no shard-scoped path exists.
- momofs implements directories, `Mkdir`/`Rmdir`, atomic `Rename`, hardlinks,
  `ReadDir`, and FUSE mount operations (`src/momofs/`); directory manifests are
  content-addressed blobs and path-keyed files preserve POSIX rename/link
  semantics (see `docs/ARCHITECTURE.md` §4i).
- Remaining POSIX gaps are byte-range/mmap writes, advisory/distributed locks,
  and scrub/GC coexistence (#1458). Metadata shard dynamic splitting is #1452.

### 11.2 Target

- Complete POSIX coherence (#1458) and dynamic shard ownership scaling
  (#1452); keep global listing scoped/efficient as metadata sharding grows.
