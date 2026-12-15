# Scrub & Self-Healing

> Updated 2026-12-15 to reflect the implemented R2 self-heal pipeline. The
> original target design for shallow/deep split and cross-node anti-entropy is
> tracked by #1440; unified background I/O throttling is #1439.

## 4.1 Implemented State

- **Integrity scrub**: `src/storage/integrity.go` runs periodic SHA-256
  verification of stored blobs (content-address re-verification), detects
  corruption, and marks bad blobs in the `quarantine` bucket.
- **Degraded read + rebuild**: `src/storage/rebuild.go` serves verified
  survivors on read (R2), restores missing/corrupt replicas to the configured
  replica count, and never propagates unverified bytes.
- **Verify-on-read / checksums**: reads verify content hashes and optional S3
  checksum headers; mismatch paths quarantine and repaired from survivors.
- **GC**: `src/storage/gc.go` removes unreferenced blobs and expired
  tombstones; GC runs with P2P delete propagation and is coordinated with
  refcount/version records.
- **Healing hooks**: metadata hints + read repair repair metadata replicas
  (`src/p2p/metadata_rpc.go`); R11 rebalance repairs placement drift.

## 4.2 Remaining Work (tracked)

- **Shallow/deep scrub split and cross-replica anti-entropy**: #1440.
- **Unified recovery QoS / throttling** for scrub, rebuild, rebalance, and EC
  repair: #1439.
- **Recovery tests against live multi-node failures** continue to expand; see
  `docs/GUIDES/TESTING.md` and failover E2E targets.

## 4.3 Target Reference Design (future extension)

The original multi-layer target remains useful for #1440:

- **Shallow scrub**: verify blob existence/local metadata and expected replica
  count; flag under-replication for repair.
- **Deep scrub**: read and verify hashes; compare replicas/metadata shards;
  detect orphaned blobs/metadata; report to durable scrub records.
- **Repair queue**: bounded rate-limited workers; under-replication,
  corruption, orphan cleanup, missing metadata reconstruction, and conflict
  logging.
- **Observability**: scrub reports, repair counters, last-success age.
