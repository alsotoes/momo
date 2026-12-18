# Tasks: Bounded Runtime Gossip/SWIM Tunables Snapshot

## Code

- [x] Add `src/p2p/tunables.go`: `GossipTunables`, bounds, patch, validation
- [x] Add atomic snapshot + change notification to `Gossiper`; loops use resettable timer
- [x] Use snapshot in heartbeat/ping/indirect/suspicion paths; `Tunables()` + `ApplyTunablesPatch`
- [x] `bootstrapP2P` returns gossiper; daemonRuntime installs providers + reload callback
- [x] Admin `POST /reload-tunables` under `requireMutationAuth` (4 KiB bounded JSON, 400/404/405/500)
- [x] Add `/health/detailed` `gossip_tunables` block and six `momo_gossip_*` gauges

## Tests

- [x] p2p snapshot defaults/zero defaults/version/source, valid/partial/no-op/invalid patches, concurrent race
- [x] heartbeat loop cadence picks up patch; suspicion timeout uses patched base; goleak
- [x] server endpoint callback/method/404/400/oversized/JSON decode; health include/omit; metrics populated/zero
- [x] Existing gossip/swim tests unchanged; `go test ./...`, `-race`, `go vet`, `gofmt`, `make lint`

## Docs / Compliance

- [x] OpenSpec change linked bidirectionally with issue #1449
- [x] Docs: ADAPTIVE_GAPS 2.5, ARCHITECTURE, P2P, CONFIGURATION `[p2p]`/admin endpoint, conf/momo.conf
- [x] ADR via `make adr-sync` + blog post 102 with bidirectional related links / STANDARDS link
- [x] `openspec validate --strict`, `make adr-sync-check`, `make blog-check`
- [x] PR `Resolves #1449` from green master; reviewer/merge gate; master + Sonar verification
