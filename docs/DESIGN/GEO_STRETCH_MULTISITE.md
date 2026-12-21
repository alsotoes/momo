# Geo Stretch / Multi-Region Replication Design (#1455)

Status: design approved for phased implementation; no implementation in this change.

## Modes

### Mode A — Synchronous two-zone stretch

- Two explicit zones (failure domains), optional witness/tiebreaker voter.
- Write quorum floor: `W >= floor(M/2)+1` AND quorum must include a majority
  in both zones or the witness; otherwise fail closed (`EIO`).
- Lease acquisition requires majority-of-configured-cluster including witness;
  minority site becomes read-only (reads remain available from local replicas).
- Metadata ring placement uses site-aware replica sets; placement fingerprint
  and epoch include site/witness; mismatch refuses new writes (#1438/#1520).
- No central coordinator; witness is a configured voter, not a new SPOF.

### Mode B — Asynchronous multi-region replication

- Local commit first; bounded WAN replication queue with backpressure (QoS
  budgets); per-tenant/bucket sync policy: destination regions, RPO seconds,
  allowed lag, compression/bandwidth cap.
- Conflicts resolved with existing vector clocks / last-write-wins; tombstones
  replicate; reads serve local unless `read_quorum=all` and lag is within policy.
- RPO is explicit: lag telemetry and audit when lag exceeds policy; system never
  claims synchronous durability for async mode.

## Failure and rollback

- Minority site never accepts writes that violate durability/quorum.
- Site loss healing uses existing hints/read-repair/anti-entropy; operator
  observability includes site health, lag, quorum floor, rejection counters.
- Rollback: disabling geo mode returns to single-region placement; no data
  format change; mixed-version nodes fail closed on fingerprint/epoch mismatch.

## Phased implementation (follow-up)

1. Stretch mode config, site/witness quorum enforcement, minority read-only,
   site-loss chaos/failover tests.
2. Async sync policy config/replay queue, RPO lag telemetry, conflict tests,
   operator runbook and rollback drills.

Single-region default remains unchanged until a phase is enabled explicitly.
