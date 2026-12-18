# Tasks: Bounded Phi-Accrual Failure Detection

## Code

- [x] Add `src/p2p/phi.go`: bounded phi tracker, math, config, hysteresis, counters, status snapshot
- [x] Add `[p2p] phi_accrual_mode` (`off|warn|enforce`), window/min-samples/threshold config with validation
- [x] Feed liveness contacts into tracker; `checkSuspicion` warn/enforce integration with threshold/2 latch
- [x] Install phi provider in daemonRuntime; add `/health/detailed` block and metrics gauges/counters
- [x] Preserve wire protocol and default `off` behavior

## Tests

- [x] Config defaults/valid/invalid bounds and min_samples<=window
- [x] Tracker math: insufficient samples, periodic low phi, delay high phi finite, jitter false-positive bound, window/peer cap
- [x] Synthetic latency/jitter/loss comparison vs timeout detector; hysteresis/no oscillation
- [x] Concurrent observe/score race; goleak; existing SWIM tests unchanged
- [x] Health include/omit; metrics populated/zero; `go test ./...`, `-race`, `go vet`, `gofmt`, `make lint`

## Docs / Compliance

- [x] OpenSpec change linked bidirectionally with issue #1459
- [x] Docs: P2P.md, ARCHITECTURE §4b, CONFIGURATION `[p2p]`, conf/momo.conf, ADAPTIVE_GAPS
- [x] ADR via `make adr-sync` + blog post 103 with bidirectional related links / STANDARDS link
- [x] `openspec validate --strict`, `make adr-sync-check`, `make blog-check`
- [x] PR `Resolves #1459` from green master; reviewer/merge gate; master + Sonar verification
