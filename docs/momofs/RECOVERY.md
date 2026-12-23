# Fast Recovery, Erasure Coding & Directory Operations

> Updated 2026-12-23. Metadata replication, hints, read repair, scheduled
> metadata snapshots/PITR, bucket snapshots, momofs directory operations, FUSE
> transport and the erasure-coding codec phase 1 are implemented. Metadata WAL,
> erasure coding Mode 4 end-to-end, and Merkle incremental sync remain open
> tracking issues (#1607, #1591, #1586).

## 9. Fast Recovery

### 9.1 Current State

- **Metadata durability**: R6 v2 quorum metadata writes, vector clocks, read
  repair, hinted handoff, and version-record replication (`src/p2p/`).
- **Backup/restore**: manual `momo backup`/`restore` wraps BoltDB snapshot I/O
  (`src/storage/storage.go`, `src/momo.go`); whole-store metadata snapshots
  with verification, retention pruning and a scheduled PITR loop shipped in
  #1457 (PR #1529), and per-bucket metadata snapshots (#1441, PR #1527) are
  exposed through S3 subresources (#1578, PR #1681). Metadata WAL / continuous
  PITR is open as #1607.
- **Data recovery**: R2 degraded reads and verified rebuild restore missing or
  quarantined blobs from survivors; RecoveryQoS bounds background repair
  (#1439, PRs #1510/#1514/#1515).
- **Incremental sync**: hinted metadata replay with bounded replay sweep
  (#1446, PR #1496) exists; Merkle-based divergence detection/incremental
  metadata sync is open as #1586.
- **Restart**: node restarts reopen local BoltDB/raw alloc state and resume
  persisted mode/adaptive state (`docs/ARCHITECTURE.md` §7b).

### 9.2 Target Work

- **Metadata WAL / continuous PITR**: #1607 (scheduled snapshots and verified
  PITR drills shipped in #1457).
- **Merkle/anti-entropy incremental sync**: #1586.
- **Prioritized parallel recovery** and bounded rate shaping: shipped in #1439
  (RecoveryQoS; erasure-coding repair plugs in as a class seam).
- **WAL** remains an open design question in #1607; add only if snapshots +
  verification are insufficient for the required RPO.

## 10. Erasure Coding

### 10.1 Current State

- Only full-replica modes are implemented: None, Chain, Splay, Primary-Splay.
- Erasure coding is specified as **mode 4** in
  `openspec/changes/erasure-coding-v1/` (issue #1427), not mode 3. Phase 1
  shipped the pure-Go GF(256) systematic k+m codec (`src/storage/erasure.go`,
  PR #1535); see `docs/ARCHITECTURE.md` (§ Erasure-Coding Codec Phase 1).
  Mode 4 end-to-end (placement, descriptor, write/read wiring, repair, GC,
  S3) is open as #1591; placement identity (#1438) and RecoveryQoS (#1439)
  prerequisites shipped.

### 10.2 Target

- Reed-Solomon `(k, m)` shards placed across failure domains using CRUSH-lite
  rules; any `k` verified shards reconstruct; read/write quorum semantics
  documented (K read; K/K+1 write rules) — codec shipped (#1427), end-to-end
  wiring tracked in #1591.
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
- Remaining POSIX gaps are byte-range/mmap/truncate coherence (#1596) and
  FUSE/distributed lock wiring (#1583); the node-local advisory lock manager
  shipped as phase 1 (#1458, PR #1536). Metadata shard dynamic splitting
  shipped (#1452, #1519).

### 11.2 Target

- Complete POSIX coherence (#1596, #1583); keep global listing scoped and
  efficient as metadata sharding grows.
