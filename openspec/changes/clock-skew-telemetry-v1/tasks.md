# Tasks: Replication Clock-Skew Telemetry

## Code

- [x] Record max observed future skew, skew refusal count, last refusal timestamp/source in ReplicationState
- [x] Add applyFrom/applyAtFrom source plumbing; handler passes remote address
- [x] Add Prometheus clock-skew series and /health/detailed replication_clock_skew block
- [x] Install telemetry provider from daemonRuntime metrics setup
- [x] Keep guard constant and existing apply semantics unchanged

## Tests

- [x] Observation/refusal/source/sanitization unit tests; stale not counted
- [x] Metrics scrape: populated, zero without provider, no source label, reset/new provider
- [x] Detailed health: include/omit, sanitized source
- [x] Handler records remote source on refusal
- [x] Existing guard tests unchanged; `-race`; goleak where needed

## Docs / Compliance

- [x] Docs updated: ADAPTIVE_GAPS 2.2, ARCHITECTURE, P2P, ERROR_CODES, CONFIGURATION operator guidance
- [x] OpenSpec linked bidirectionally with issue #1447 (`Spec:` link)
- [x] ADR via `make adr-sync` + blog post 099 with bidirectional related links / STANDARDS link
- [x] `go build ./...`, `go test ./...`, `go vet`, `gofmt`, `make lint`, `openspec validate --strict`, `adr-sync-check`, `blog-check`
- [x] PR `Resolves #1447` from green master; reviewer/merge gate; master + Sonar verification
