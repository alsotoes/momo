# Tasks — Eliminate Singletons + Hardcoded Constants

## Phase 1 — Eliminate Pheromone Router Singleton
- [x] `DefaultRouter` deleted; `NewPheromoneRouter()` is the only constructor.
- [x] The unused `DownloadWithFallback` wrapper is gone: production code already
  called `DownloadWithFallbackRouter`, so the singleton existed only to give the
  wrapper a default. The router is now a required argument.
- [x] A nil router returns `EINVAL` instead of silently falling back to shared
  state — a missing dependency is a programming error, not a behaviour switch.
- [x] Tests construct their own router; a dedicated test covers the nil case.
- [x] Caller lifetime is explicit: whoever downloads decides how long learned
  trails live, so two clients in one process no longer interfere.

## Phase 2 — Eliminate Global Payload Pool
- [x] The replication payload pool is now a `replicationPool` instance owned by
  the `ChangeReplicationModeServer` listener: its backing `sync.Pool`, adaptive
  target and size learner are per server, so two daemons in one process cannot
  resize or drain each other. The exported CLI helper keeps its own instance.
- [x] No package-level `payloadPool`/`payloadPoolTarget`/learner remain; the
  test-only swap is a method on the instance (`setBackingPool`).
- [x] Unit tests: adaptive growth/clamp/threshold, guarded release, and an
  isolation test proving one pool's resize leaves another at the floor.
- [x] Superseded: no `payloadPool` field on `Daemon` and no
  `payload_pool_capacity` key. The pool is adaptive (#1145), so a fixed capacity
  would be a downgrade; the per-listener instance is the isolation boundary.
- [x] `ChangeReplicationModeServer` uses its listener's pool for propagation;
  `ChangeReplicationModeClient` (CLI helper) keeps a separate instance.
- [x] `TestReplicationPoolsAreIndependent` proves one pool's growth leaves
  another at the floor.

## Phase 3 — Encapsulate Replication State
- [x] Add `src/server/replication_state.go`: `ReplicationState` owns the mutex,
  mode, and last-change data, with `snapshot`/`current`/`set`/`apply`/`applyAt`.
  (Deviation: it is a standalone injected value rather than a field on `Daemon`,
  so both the data listener and the mode-change listener can share one instance
  without another `Daemon` signature refactor.)
- [x] Remove the package-level globals (`replicationStateMutex`,
  `currentReplicationMode`, `replicationState`) and the free accessor functions
  from `src/server/replication.go`.
- [x] `src/momo.go` `runServer` creates one `ReplicationState` and passes it to
  `runMainDaemon` (`Daemon`) and `runReplicationServer`
  (`ChangeReplicationModeServer`).
- [x] Group the mode-change listener's dependencies into `modeChangeHandler`
  (factory, config, state, limiter, token, pool), so the state is injected, not
  read from a package global.
- [x] Propagation is no longer keyed to node 0 (completed with #1144): any node
  that applies a change propagates it under the timestamp guard.
- [x] Unit tests: state isolation between instances, concurrent access under
  `-race`, timestamp ordering (stale/duplicate/zero), and clock-skew bounds.

## Phase 4 — Externalize Hardcoded Constants
- [x] `[server]` section: `handshake_timeout` (default 10 s),
  `metadata_deadline` (default 60 s), `max_concurrent_connections`
  (default 1000); all must be positive.
- [x] `[coordination] propagation_timeout` (default 11 s, must be positive).
- [x] Wire the deadlines through `src/server/deadlines.go`, which also supplies the
  historical default when the value is absent or zero (older configs and tests
  that build `common.Configuration` directly keep working).
- [x] `replication.go` acceptance semaphore uses
  `cfg.Server.MaxConcurrentConnections`; the client ACK wait keeps its own
  `clientAckTimeout` constant because it is a client-side guard, not a server
  propagation budget.
- [x] `[replication] payload_pool_capacity` — intentionally not added: the pool
  is adaptive (`payloadPoolMinCapacity` .. 1 MiB, learned from observed sizes,
  #1145), so a fixed knob would be a downgrade.
- [x] `src/client/pheromone.go` evaporation interval — the package-level
  `DefaultRouter` is gone; each router instance owns its adaptive evaporation
  value, so the constant is a default, not shared state.
  - `src/server/replication.go:271` → `cfg.Coordination.PropagationTimeout`
- [x] `src/common/struct.go` carries the new config fields (`HandshakeTimeout`, `MetadataDeadline`, `MaxConcurrentConnections`, `PropagationTimeout`).
- [x] Integration tests: `deadlines_test.go` and `config_coordination_test.go` assert the configured values drive behavior.

## Phase 5 — Dependency Injection Wiring
- [x] `src/momo.go`: dependencies are constructed at the entry point and passed
  in. `runServer` creates `ReplicationState`; the metrics loop receives its
  mode store; P2P handles, OPRF, and the admission controller are built once in
  `daemonRuntime` (no package globals).
- [x] `Daemon` accepts injected dependencies (`*ReplicationState`); the rest of
  its collaborators are constructed inside `daemonRuntime`, which is the
  composition root for one node.
- [x] `src/client/client.go` accepts a `PheromoneRouter` parameter
  (`DownloadWithFallbackRouter`); there is no package-level `DefaultRouter`.
- [x] Call sites verified: client tests construct routers explicitly; the CLI
  upload path does not select replicas, so no production download site needs
  wiring yet.
- [x] Unit test: `TestPheromoneRoutersAreIsolated` proves two routers do not
  share trails.

## Phase 6 — Test Infrastructure + Adaptive Integration
- [x] Tests construct their own state: replication-state, mode-change handler,
  and router tests use local instances; `-race` and goleak runs are clean.
- [x] Adaptive integration completed under #1145 (closed): admission and
  pheromone tuning consult their controllers when enabled and otherwise use
  configured values.
- [x] `docs/GUIDES/CONFIGURATION.md` documents the keys introduced by earlier
  phases (`handshake_timeout`, `metadata_deadline`,
  `max_concurrent_connections`, `propagation_timeout`).
- [x] `docs/ARCHITECTURE.md` gained a Dependency Injection section listing every
  seam, its construction site, and its consumer.

## Phase 7 — Validation
- [x] `go build ./...` clean.
- [x] `go test ./...` passes (including `-race` on the server package).
- [x] `go vet`, `gofmt -l` clean.
- [x] `go work vendor` parity (Rule 25).
- [x] Chaos: replication-state concurrency test runs 50 goroutines under
  `-race`; goleak guards the client/server suites.
- [x] Benchstat: `BenchmarkReplicationModeSwitch` = ~45 ns/op, 0 allocs/op.
- [x] Blog: `docs/adr/0076-eliminate-singletons-v1.no-blog.md` justifies the
  exemption (internal refactor).
- [x] Cross-phase requirements satisfied by the landing PRs (#1383, #1400) and
  the final reconciliation commit.
- [x] No final `Resolves #1149` PR: the work landed as separate reviewed PRs;
  the umbrella is closed with a reconciliation comment.

## Cross-Phase Requirements
- [x] `go build ./...` clean: enforced on every landing.
- [x] `go test ./...` passes: enforced on every landing.
- [x] `go vet`, `gofmt -l` clean.
- [x] `go work vendor` parity (Rule 25).
- [x] Blog: `docs/adr/0076-eliminate-singletons-v1.no-blog.md` (internal refactor).
- [x] ADR sync (Rule 78) — `make adr-sync`.
- [x] No final `Resolves #1149` PR: landed as reviewed PRs (#1383, #1400) plus a
  reconciliation commit; the umbrella is closed with a rationale comment.

## Definition of Done (Per Phase)
- All phase tasks checked
- All tests pass (including parallel)
- No global mutable state accessed in hot paths
- All constants configurable or adaptive
- Reviewer ✅ gate (Rule 55)