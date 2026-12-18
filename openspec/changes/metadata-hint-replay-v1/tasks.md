# Tasks: Configurable Metadata-Hint Replay Cadence

## Code

- [x] Add `[momofs] metadata_hint_replay_seconds` (default 300, range 5..3600, EINVAL invalid)
- [x] Resolve interval in server and pass to `startHintReplaySweep`
- [x] Add per-peer in-flight replay guard in `MetadataRPCProvider`
- [x] Add `CASStore.MetadataHintStats` pending count + oldest timestamp
- [x] Emit pending hint/replay lag metrics and optional `/health/detailed` block

## Tests

- [x] Config default/override/invalid/non-integer; metadata_ttl refusal unchanged
- [x] Interval resolution/default; sweep cadence; missed ALIVE transition converges; nil/cancel
- [x] Per-peer replay serialization/race and guard release on failure
- [x] Hint stats, metrics populated/zero, health include/omit
- [x] `go test ./...`, `go test -race` touched packages, goleak, `go vet`, `gofmt`, `make lint`

## Docs / Compliance

- [x] OpenSpec change linked bidirectionally with issue #1446
- [x] Docs: ADAPTIVE_GAPS 2.1, ARCHITECTURE §4j, P2P, CONFIGURATION `[momofs]`, conf/momo.conf
- [x] ADR via `make adr-sync` + blog post 100 with bidirectional related links / STANDARDS link
- [x] `openspec validate --strict`, `make adr-sync-check`, `make blog-check`
- [x] PR `Resolves #1446` from green master; reviewer/merge gate; master + Sonar verification
