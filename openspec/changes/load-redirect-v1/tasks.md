# Tasks: Load-Aware Read Redirection and Swarm Cohesion

## Code

- [x] Add `readRedirectSource` seam and verified one-hop redirect in `CASStore.openVerifiedBlob`
- [x] Add `[load_redirect]` config parsing/defaults/validation
- [x] Add bounded `loadRedirectPolicy` (saturation + cohesion, alive/fresh/placement/cooldown)
- [x] Wire policy in daemonRuntime and `DaemonRebuildSource`
- [x] Add `PeerAlive`; expose counters and `load_redirect` health block

## Tests

- [x] Config default/valid/invalid
- [x] Policy healthy/saturated/unknown/dead/stale/cooldown/cohesion/placement/single-node
- [x] Storage redirect success, failed-target fallback, no redirect
- [x] Metrics/health populated/zero/omit
- [x] Existing suites unchanged; go test ./..., -race, go vet, gofmt, make lint

## Docs / Compliance

- [x] OpenSpec change linked bidirectionally with issue #1451
- [x] Docs: ADAPTIVE_GAPS, ADAPTIVE_SYSTEMS #11, ARCHITECTURE, P2P, CONFIGURATION, conf/momo.conf
- [x] ADR via `make adr-sync` + blog with bidirectional related links / STANDARDS link
- [x] `openspec validate --strict`, `make adr-sync-check`, `make blog-check`
- [x] PR `Resolves #1451` from green master; reviewer/merge gate; master + Sonar verification
