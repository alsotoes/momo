# Tasks — Cooperative Peer Cache and Persistent Client Cache

## Code
- [ ] Add explicit config/bounds for cooperative peer cache and optional persistent client cache (disabled defaults).
- [ ] Implement bounded cache advertisement/gossip and cache-aware candidate selection; never count cache as replica.
- [ ] Add expiry/eviction/verification fallback and metrics (hits/misses/evictions/size).
- [ ] Phase 2: persistent client disk cache with metadata-version/ETag validation, restart reuse, corruption handling, and auth/tenant checks.

## Tests
- [ ] Cache hit/miss/expiry/eviction/corrupt-entry fallback tests; cache-not-replica scrub/rebuild test.
- [ ] Tenant/ACL isolation tests; stale version/restart persistence tests for client cache.
- [ ] Load/latency benchmark; `-race`, `goleak.VerifyNone(t)`, ephemeral ports (Rule 40) for peer paths.

## Docs
- [ ] Update `docs/ARCHITECTURE.md`, `docs/REFERENCE/P2P.md`, `docs/GUIDES/CONFIGURATION.md`, `conf/momo.conf`, `docs/REFERENCE/ADAPTIVE_GAPS.md` if applicable.
- [ ] ADR synced (`make adr-sync`).
- [ ] Blog post per Rule 76.
- [ ] `make blog-check` and `make adr-sync-check`.
