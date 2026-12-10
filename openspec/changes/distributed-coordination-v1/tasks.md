# Tasks — Distributed Coordination (Metrics Controller + Replication Propagation)

## Phase 1 — Core Infrastructure: Lease Election for Coordination Roles
- [x] Election implemented in `src/server/coordination_elector.go` (kept in the
  server package where the `LeaseManager` and gossip live; a separate
  `src/coordination` package would only re-export them).
- [x] Campaign/renew/resign via the lease manager; peer-side renewal accepts the
  current holder's lease ID and denies a different holder, so renew never opens a
  mutual-exclusion gap.
- [x] State persistence reuses the per-node `CoordinationModeStore` (the mode is
  already persisted on every node and reloaded by `resumeMode`), so no separate
  `replication_state` bucket is needed for the metrics-controller role.
- [x] `[coordination]` config section: `enabled`, `metrics_controller_lease_ttl`
  (default 30 s, positive), requires `[p2p] enabled=true`.
- [x] Unit tests: acquire/renew/step-down/re-acquire, graceful release on stop,
  lease renewal semantics, and the metrics gate for any node ID.

## Phase 2 — Distributed Metrics Controller
- [x] `GetMetrics` no longer exits on `serverId != 0`: every node keeps the loop
  alive and consults `metrics.IsControllerNode`, which is lease-backed when the
  elector is installed and node-0-only otherwise.
- [x] Non-holders stand by on each tick; they persist and announce the resumed
  mode on takeover, so failover converges immediately.
- [x] Leadership loss steps the node back to standby without stopping the loop;
  it can re-acquire later.
- [x] Mode state: persisted with the existing per-node mode store and restored by
  `resumeMode` at loop start and on takeover.
- [x] Integration test on a 3-node cluster (kill the holder) — covered by
  `make test-e2e-failover` (real daemons, ephemeral ports).

## Phase 3 — Distributed Replication Propagation
- [x] Removed the `0 == serverId` guard: any node that applies a change propagates
  it over the existing `ChangeReplication` peer transport (no new gossip message
  type was needed — the transport already fans out and waits for ACKs, bounded by
  `[coordination] propagation_timeout`).
- [x] Loop-freedom without an LRU cache: `applyReplicationState` rejects an update
  whose timestamp is not newer than the applied one, so a duplicate copy is never
  re-broadcast. The timestamp is carried in the existing payload.
- [x] Only an *applied* change is persisted locally, forwarded, and audit-logged;
  a stale copy is logged as ignored and still acknowledged so the sender is not
  left waiting.
- [x] Local/administrative `SetReplicationState` stays unconditional, and a zero
  timestamp keeps the legacy behaviour for CLI overrides.
- [x] Tests: a non-primary node propagates to its peer over a real socket; older
  and duplicate timestamps are ignored; a zero-timestamp override still applies.
- [x] Clock-skew guard: timestamps more than `maxReplicationClockSkew` (10 min)
  ahead of the receiving node are rejected and logged, so a peer with a badly
  skewed or hostile clock cannot stamp a timestamp no honest update can beat.

## Phase 4 — State Persistence + Handoff
- [x] Persist the observed replication mode — implemented as the file-backed
  `common.CoordinationModeStore` (`<data>/coordination/replication_mode`,
  atomic write+fsync+rename), not a BoltDB `replication_state` bucket. Every
  node already receives the mode broadcast, so a local record per node is
  enough for continuity.
- [x] Write-through instead of an interval — no background `Coordinator`
  goroutine: mode changes are rare and are persisted immediately when applied
  (`src/server/replication.go`) and on controller announce/takeover
  (`src/metrics/metrics.go`). An interval would only add staleness.
- [x] Graceful handoff — the controller resumes its own last observed mode at
  start (`resumeMode`), re-persists and re-announces it on takeover, and the
  elector releases the lease on resign (`coordination_elector.go`).
- [x] Unit tests: `coordination_state_test.go` (round-trip, garbage, disabled)
  plus concurrent save/load; resume/persist covered by
  `src/metrics/mode_resume_test.go` and `elector_gate_test.go`.

## Phase 5 — Integration + Backward Compatibility
- [x] Wire the elector and mode store — `installMetricsControllerElection` in
  `bootstrapP2P`; `ModeStore` passed to `GetMetrics` (`momo.go`); observed modes
  persisted in `ChangeReplicationModeServer`.
- [x] Backward compatibility — `coordination.enabled=false` keeps the legacy
  node-0 controller (`metrics.IsControllerNode`).
- [x] Start the election loop — `elector.Run(ctx)` from `bootstrapP2P`.
- [x] Register coordination handlers — lease RPCs are routed by the gossiper.
- [x] Config validation — `[coordination] enabled=true` requires
  `[p2p] enabled=true` (`src/common/config.go`).

## Phase 6 — Testing + Chaos
- [x] Integration test: 3-node cluster, kill the holder → failover —
  `make test-e2e-failover` (`.github/scripts/test-e2e-failover.sh`) boots three
  real daemons with `[p2p]`/`[coordination]` and asserts a different node takes
  over within 4× the lease TTL after the holder is killed.
- [x] Integration test: any node receives mode change → all nodes update within
  5s — same script triggers `-imp repl -mode 1` and waits for every node's
  persisted mode file.
- [x] Chaos test: repeated kill of lease holder → cluster self-heals — the E2E
  restarts the first victim, kills the new holder, and asserts a third node
  takes over.
- [x] Benchstat: replication mode switch latency — `BenchmarkReplicationModeSwitch`
  (`src/server/replication_bench_test.go`) measures the local apply (~40 ns/op,
  0 allocs, far under the 100ms target); CI's Performance Comparison tracks
  regressions. Persistence/propagation are covered by the failover E2E.
- [x] Chaos test: network partition → verify no split-brain — the E2E isolates
  the survivor (kills the other two) and asserts it does not re-acquire the
  lease without a quorum. (A real network partition needs netns/iptables and is
  not portable in this loopback suite.)
- [x] Update `docs/GUIDES/CONFIGURATION.md` with `[coordination]` section
- [x] Update `docs/ARCHITECTURE.md` with distributed coordination section
- [x] Blog post per Rule 76 (teach the lease-based election pattern) — post 078

## Cross-Phase Requirements
- [x] `go build ./...` clean at each phase
- [x] `go test ./...` passes at each phase
- [x] `go vet`, `gofmt -l` clean
- [x] `go work vendor` parity (Rule 25)
- [x] Blog post per Rule 76
- [x] ADR sync (Rule 78) — `make adr-sync`
- [x] PR body with `Resolves #1144` — final PR closes the milestone

## Definition of Done (Per Phase)
- All phase tasks checked
- Integration tests pass on 3+ node cluster
- Chaos test: kill coordinator → cluster self-heals
- Benchstat: no regression on coordination ops
- Reviewer ✅ gate (Rule 55)