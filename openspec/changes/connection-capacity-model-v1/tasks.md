# Tasks: Connection-Capacity Model and Basis Telemetry

## Code

- [x] Add `[server] connection_capacity_model` (`fixed` default, `derived` opt-in, EINVAL invalid)
- [x] Add `ConnectionCapacityInfo` model + `sizeConnectionCapacity` with fixed/derived estimates, clamps, binding constraint
- [x] Keep fixed mode historical 4 MiB capacity identical; derived uses named buffer coefficients and measured RAM
- [x] Expose live controller snapshot and install provider in daemonRuntime
- [x] Add `/health/detailed` `connection_capacity` block and four Prometheus gauges (zero without provider)

## Tests

- [x] Config default/derived/invalid
- [x] Fixed formula equality, max clamp; derived estimate/components, RAM ceiling difference, binding constraint fd/ram/clamp
- [x] Snapshot live current limit/active; homeostatic update reflected
- [x] Metrics populated/zero; health include/omit
- [x] Existing concurrency/homeostasis tests unchanged; `go test ./...`, `-race`, goleak, `go vet`, `gofmt`, `make lint`

## Docs / Compliance

- [x] OpenSpec change linked bidirectionally with issue #1448
- [x] Docs: ADAPTIVE_GAPS 2.4, ARCHITECTURE homeostatic admission, CONFIGURATION `[server]`, conf/momo.conf
- [x] ADR via `make adr-sync` + blog post 101 with bidirectional related links / STANDARDS link
- [x] `openspec validate --strict`, `make adr-sync-check`, `make blog-check`
- [x] PR `Resolves #1448` from green master; reviewer/merge gate; master + Sonar verification
