# Change: Decompose the Server Daemon into a Runtime

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1395
- https://github.com/alsotoes/momo/issues/1149 (parent: eliminate singletons, per-node injected dependencies)

## Why

`Daemon` (`src/server/server.go`) is a single 933-line function with cognitive complexity 399. The lint/Sonar gate measures *changed* functions at 15, so any edit to `Daemon` fails new-code CI. That blocks the remaining #1149 work: replication-state injection (Phase 3) and dependency wiring (Phase 5) both need to change `Daemon`. It also makes routine daemon changes dangerous.

## What Changes

Split the function with no behavior change:

- `Daemon` validates its inputs, builds a `daemonRuntime`, and runs it.
- `daemonRuntime` carries the configuration, listener, storage, rebuild source, cluster map, metrics, secrets, P2P handles, OPRF service, and concurrency controller.
- Setup is grouped into helpers (storage/tenancy, background services, P2P, OPRF, concurrency).
- The accept loop and per-connection handler move to `run` and `serveConnection`.
- The ingest path is grouped into helpers: communicator capability injection, handshake/mode resolution, metadata validation, dedup, placement, per-mode replication, forward tracking, write-quorum, and success metrics.

## Non-Goals

- No new configuration, protocol, or behavior.
- No singleton removal in this change; it only makes #1149 Phase 3/5 implementable.
- No performance work; hot paths keep the same calls.

## Consequences

### Positive
- The daemon becomes changeable under the complexity gate.
- #1149 Phases 3 and 5 are unblocked.
- Dependencies concentrate in `daemonRuntime` instead of ad-hoc locals captured by closures.

### Negative
- One added indirection layer.
- A large atomic diff that must preserve behavior exactly; verified by unchanged tests plus E2E.
