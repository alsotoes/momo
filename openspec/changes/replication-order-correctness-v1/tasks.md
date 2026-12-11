# Tasks — Replication-Order Correctness and Observation

## Code
- [ ] Constraint: treat `ReplicationPrimarySplay` as replicated; permutation test
  that None never precedes any durable mode.
- [ ] Broadcast: return succeeded/failed peer counts from
  `pushNewReplicationMode`; feed failure into observation with documented
  partial-success semantics.
- [ ] Scoring: throughput = bytes/second; neutral unmeasured latency prior;
  decaying p99 (EWMA or windowed).
- [ ] Observation: record completed uploads (mode, success, latency, bytes) with
  an explicit source policy and no double-counting; disabled = no observations.
- [ ] Downgrade: external-client downgrade uses the active dynamic order with a
  static fallback.

## Tests
- [ ] Constraint permutations including PrimarySplay.
- [ ] Broadcast all-success, partial, and total-failure observation.
- [ ] Throughput unit, unmeasured-latency prior, p99 recovery.
- [ ] Upload observation under enabled/disabled and source policy.
- [ ] Downgrade dynamic vs static order.
- [ ] `-race` on tracker/controller; full suite with feature disabled.

## Docs
- [ ] Update dynamic replication order docs with observation semantics and
  source policy.
- [ ] ADR synced (`make adr-sync`).
- [ ] Blog post per Rule 76.
