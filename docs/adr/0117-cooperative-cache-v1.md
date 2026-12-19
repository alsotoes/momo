# 0117-cooperative-cache-v1

## Status
Proposed

## Confidence
Low

## Context
Reads had no bounded local memory cache and peers could not advertise cached
blobs, so hot reads always touched local disk/remote replicas and cooperative
selection had no cache signal. Clients also re-downloaded from servers after
restart with no optional local persistent cache.

## Decision
- Bounded server read cache: `[cache]` SHALL default to disabled (`max_bytes=8388608`, `ttl_seconds=60`); invalid bounds fail load with `EINVAL`. When enabled, `openVerifiedBlob` SHALL serve verified cached bytes on hit, count hits/misses, populate only on a clean full read whose bytes re-hash to the content hash, evict LRU within `max_bytes`, miss expired entries, and clear on quarantine/drop. The cache SHALL NOT be metadata, placement, scrub, GC, rebuild, or replication state.
- Bounded cache advertisement and cache-aware selection: Gossip `MsgCache` SHALL encode at most 8 fixed-width 64-byte hex hashes and SHALL reject malformed/oversized payloads with `EBADMSG`. Peers SHALL store the last advertisement. Load-redirect candidate selection SHALL prefer a healthy placement peer advertising the hash while retaining alive, fresh, healthy, less-loaded, cooldown, and one-hop constraints.
- Persistent client cache with validation: `[client_cache]` SHALL default disabled (`max_bytes=8388608`, `ttl_seconds=86400`; `dir` defaults to the user cache directory). When enabled, `Download` SHALL check a per-tenant keyed file before dialing, verify payload hash against `contentHash`, remove corrupt/expired entries and fall back to the server, decrypt hits into a bounded buffer, and write entries atomically with oldest-mtime eviction. OPRF mode SHALL disable the client cache.
- Telemetry: The server SHALL emit `momo_read_cache_hits_total`, `momo_read_cache_misses_total`, `momo_read_cache_evictions_total`, `momo_read_cache_entries`, and `momo_read_cache_bytes`, plus an optional `/health/detailed` `read_cache` block omitted when disabled. The client SHALL expose `GetClientCacheStats` counters.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Planned
- **Tests**: Planned
- **Docs**: Planned
- **Blog post**: docs/blog/posts/106-cooperative-cache-hint-not-replica.md

## References
- Issue: #1466
- PR: 
- Spec: `openspec/changes/cooperative-cache-v1/`
- Blog: docs/blog/posts/106-cooperative-cache-hint-not-replica.md

