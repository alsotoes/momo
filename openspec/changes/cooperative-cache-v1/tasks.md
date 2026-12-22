# Tasks: Cooperative Peer Cache and Persistent Client Cache

## Code

- [x] Bounded server read cache (`src/storage/read_cache.go`) + openVerifiedBlob integration/clears
- [x] `[cache]` / `[client_cache]` config defaults and validation
- [x] Bounded `MsgCache` encode/decode + gossip provider/peer storage/handler
- [x] Cache-aware load-redirect candidate preference
- [x] Persistent client cache (`src/client/cache.go`) + Download hit/store/fallback
- [x] Server read-cache metrics + `/health/detailed` `read_cache`

## Tests

- [x] Tests: storage cache, gossip ad, redirect preference, client cache, config, metrics/health
- [x] Full build/test/vet/gofmt/lint + PR/merge/master checks

## Docs

- [x] Docs: ARCHITECTURE, P2P, CONFIGURATION, conf/momo.conf, ADAPTIVE_GAPS
- [x] ADR via `make adr-sync`, blog post with bidirectional related links, validators
