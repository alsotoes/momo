# Scrub & Self-Healing

> Updated 2026-12-23 to reflect the implemented R2 self-heal pipeline. The
> shallow/deep scrub split shipped in #1440 (PR #1531); unified background I/O
> throttling shipped as RecoveryQoS (#1439, PRs #1510/#1514/#1515).
> Cross-replica anti-entropy and Merkle sync remain open as #1586.

## 4.1 Implemented State

- **Integrity scrub**: `src/storage/integrity.go` runs periodic SHA-256
  verification of stored blobs (content-address re-verification), detects
  corruption, and marks bad blobs in the `quarantine` bucket. `[storage]
  scrub_depth` selects deep (default, full hash verification) or shallow
  (existence-only) sweeps (#1440, PR #1531).
- **Degraded read + rebuild**: `src/storage/rebuild.go` serves verified
  survivors on read (R2), restores missing/corrupt replicas to the configured
  replica count, and never propagates unverified bytes.
- **Verify-on-read / checksums**: reads verify content hashes and optional S3
  checksum headers; mismatch paths quarantine and repaired from survivors.
- **GC**: `src/storage/gc.go` removes unreferenced blobs and expired
  tombstones; GC runs with P2P delete propagation and is coordinated with
  refcount/version records.
- **Healing hooks**: metadata hints with a bounded replay sweep (#1446, PR
  #1496) + read repair repair metadata replicas (`src/p2p/metadata_rpc.go`);
  R11 rebalance repairs placement drift; GC pinning (#1464/#1577) protects
  blobs from collection while a policy pin is active.
- **Background budget**: one shared RecoveryQoS scheduler governs scrub,
  rebuild and rebalance with per-class ops/byte buckets and foreground pause
  hysteresis (#1439).

## 4.2 Remaining Work (tracked)

- **Cross-replica shallow/deep anti-entropy and Merkle sync**: #1586.
- **Per-blob stored CRC32C checksum in `ObjectMeta`**: #1575.
- **Erasure-coding repair class**: #1591 (RecoveryQoS leaves the seam).
- **Recovery tests against live multi-node failures** continue to expand; see
  `docs/GUIDES/TESTING.md` and failover E2E targets.

## 4.3 Target Reference Design (future extension)

The original multi-layer target remains useful for #1586 (shallow/deep scrub
itself shipped in #1440):

- **Shallow scrub**: verify blob existence/local metadata and expected replica
  count; flag under-replication for repair.
- **Deep scrub**: read and verify hashes; compare replicas/metadata shards;
  detect orphaned blobs/metadata; report to durable scrub records.
- **Repair queue**: bounded rate-limited workers; under-replication,
  corruption, orphan cleanup, missing metadata reconstruction, and conflict
  logging.
- **Observability**: scrub reports, repair counters, last-success age.
