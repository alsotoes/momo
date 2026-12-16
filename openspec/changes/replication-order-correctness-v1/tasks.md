# Tasks — Replication-Order Correctness and Observation

## Code
- [x] Constraint: treat `ReplicationPrimarySplay` as replicated; permutation test
  that None never precedes any durable mode.
- [x] Broadcast: return succeeded/failed peer counts from
  `pushNewReplicationMode`; feed failure into observation with documented
  partial-success semantics.
- [x] Scoring: throughput = bytes/second; configurable neutral unmeasured
  latency prior (`unmeasured_latency_prior`, default 0.5); decaying p99 via
  EWMA using `alpha`; dynamic recomputation of best latency/throughput
  extrema; permutation/edge tests.
- [x] Observation: add `[replication_order] observation_source`
  (`control_plane` default, `data_path` opt-in; reject invalid values with
  `EINVAL`); observe controller-local completed `Chain`/`Splay` uploads
  (mode, success, latency, bytes) through an injected `daemonRuntime` observer
  with no double-counting; exclude `PrimarySplay`/`ReplicationNone`; disabled =
  no observations.
- [x] Downgrade: external-client downgrade uses the active dynamic order with a
  static fallback.
- [x] Follow-up issues linked in proposal/spec: #1473 (`finalTs`), #1474
  (trusted PrimarySplay feedback / shadow mode / guardrails / telemetry), #1475
  (decentralized SWIM observation / exploration / contextual sizing).

## Tests
- [x] Constraint permutations including PrimarySplay; None always last.
- [x] Broadcast all-success, partial, and total-failure observation.
- [x] Throughput unit, unmeasured-latency prior default/configurable, p99
  recovery, dynamic extrema under workload shift.
- [x] Upload observation under enabled/disabled, control-plane/data-path policy,
  controller-only, PrimarySplay/None exclusion, bytes/latency/success fields.
- [x] Downgrade dynamic vs static order.
- [x] Config parsing defaults, override, invalid observation source, invalid
  prior bounds.
- [x] `-race` on tracker/controller; full suite with feature disabled.

## Docs
- [x] Update `docs/GUIDES/CONFIGURATION.md`, `conf/momo.conf`,
  `docs/REFERENCE/POLYMORPHIC_SYSTEM.md`, `docs/ARCHITECTURE.md` §4g-bis/§7b,
  `docs/REFERENCE/ADAPTIVE_GAPS.md` with observation semantics and source
  policy.
- [x] ADR synced (`make adr-sync`).
- [x] Blog post per Rule 76 and `make blog-check`.
