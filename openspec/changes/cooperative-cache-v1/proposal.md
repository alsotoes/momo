---
github_issue_id: 1466
github_issue_url: https://github.com/alsotoes/momo/issues/1466
github_issue_title: "feat(cache): add cooperative peer cache advertisement and persistent client cache"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low, design]
github_pr_id:
---
# Change: Cooperative Peer Cache Advertisement and Persistent Client Cache

**PR:** https://github.com/alsotoes/momo/pull/1506

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1466 (tracking)
- https://github.com/alsotoes/momo/issues/1451 (load-aware read redirection sibling)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)

## Why

Reads had no bounded local memory cache and peers could not advertise cached
blobs, so hot reads always touched local disk/remote replicas and cooperative
selection had no cache signal. Clients also re-downloaded from servers after
restart with no optional local persistent cache.

## What Changes

- `src/storage/read_cache.go` (new): opt-in bounded in-memory blob read cache
  with TTL, deterministic LRU eviction, hash-verified insert, byte/entry budget,
  stats (`ReadCacheStats`: hits/misses/evictions/expirations/entries/bytes).
  Wired into `CASStore.openVerifiedBlob` (cache hit before local/redirect,
  populate only on clean full read with re-derived hash check); cleared on
  quarantine/drop/GC. Never a replica: not in metadata/placement/scrub/GC/
  rebuild/replication accounting.
- `src/p2p/types.go`/`gossip.go`: bounded `MsgCache` (type 29) advertises at
  most 8 fixed 64-byte hex hashes (`EncodeCacheAdvertisement`/
  `DecodeCacheAdvertisement`, malformed/oversized rejected `EBADMSG`);
  `SetCacheProvider`, `PeerCache`, `Peer.SetCache/CachedHashes`.
- `src/server/load_redirect.go`: candidate selection prefers a healthy
  placement peer that advertised the hash in `MsgCache`, still requiring
  alive/fresh/healthy/less-loaded/cooldown/one-hop constraints.
- `src/common/config.go`/`struct.go`: optional `[cache]` (`enabled=false`,
  `max_bytes=8MiB`, `ttl_seconds=60`) and `[client_cache]` (`enabled=false`,
  `dir=""` -> user cache dir, `max_bytes=8MiB`, `ttl_seconds=86400`); invalid
  bounds fail load with `EINVAL`.
- `src/server/daemon_runtime.go`: arm read cache on boot and install gossip
  cache provider when enabled.
- `src/server/metrics_exporter.go`: `momo_read_cache_hits_total`,
  `momo_read_cache_misses_total`, `momo_read_cache_evictions_total`,
  `momo_read_cache_entries`, `momo_read_cache_bytes`, optional
  `/health/detailed` `read_cache` block.
- `src/client/cache.go` (new) + `client.Download`: optional persistent
  per-tenant client cache keyed by tenant+wire name+content hash; atomic
  temp+rename writes; hash verified on read/write; TTL expiry; bounded byte
  budget with oldest-mtime eviction; corrupt/stale/removal falls back to the
  server; skipped under OPRF (plaintext dedup hash does not match wire bytes);
  `GetClientCacheStats` exposes hits/misses/evictions/expirations/corruptions.
  Cache hits never bypass server auth/ACL: a miss always goes through the
  normal server handshake/auth; cache is local per-client identity.
- Tests/config/docs/OpenSpec/ADR/blog as below.

## Non-Goals

- No durability/placement change; cache never counted as a replica; no
  cross-tenant cache sharing; no protocol/wire change beyond bounded gossip
  `MsgCache`; no cache encryption redesign (client cache stores raw wire
  payload validated by content hash, same trust boundary as local disk).
