# Tasks: Bounded Access Heat for Cold-Data Shedding

## Code

- [x] Add `src/storage/access_heat.go` fixed sketch, decay/clear, eviction counters, stats
- [x] Wire `CASStore.Get` recording and DropBlob/GC/quarantine cleanup
- [x] Add `[rebalance] access_heat_enabled` default-off config key with validation
- [x] Arm sketch in daemonRuntime; use heat ordering in rebalance shed + join migration with fallback
- [x] Expose `access_heat` health block and five `momo_access_heat_*` metrics

## Tests

- [x] Storage sketch disabled no-op, record/decay/clear/stats, Get/Drop integration, bounds, benchmark
- [x] Config default/true/invalid
- [x] Rebalance hot retained/cold shed first, unknown/disabled oldest fallback, tie-break
- [x] Health include/omit, metrics populated/zero
- [x] Existing rebalance tests unchanged; go test ./..., -race, go vet, gofmt, make lint

## Docs / Compliance

- [x] OpenSpec change linked bidirectionally with issue #1442
- [x] Docs: ADAPTIVE_GAPS, ARCHITECTURE §4g-bis, CONFIGURATION `[rebalance]`, conf/momo.conf
- [x] ADR via `make adr-sync` + blog post 104 with bidirectional related links / STANDARDS link
- [x] `openspec validate --strict`, `make adr-sync-check`, `make blog-check`
- [x] PR `Resolves #1442` from green master; reviewer/merge gate; master + Sonar verification
