# Cooperative Peer Cache Advertisement and Persistent Client Cache

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1466

Add opt-in bounded server read caching, bounded gossip cache advertisement
used only for candidate preference, and an optional persistent validated client
cache, without changing durability, placement, or auth boundaries.

## ADDED Requirements

### Requirement: Bounded server read cache

`[cache]` SHALL default to disabled (`max_bytes=8388608`, `ttl_seconds=60`);
invalid bounds fail load with `EINVAL`. When enabled, `openVerifiedBlob` SHALL
serve verified cached bytes on hit, count hits/misses, populate only on a
clean full read whose bytes re-hash to the content hash, evict LRU within
`max_bytes`, miss expired entries, and clear on quarantine/drop. The cache
SHALL NOT be metadata, placement, scrub, GC, rebuild, or replication state.

#### Scenario: Hit after full verified read

**Given** the read cache is armed and a local blob is read to completion
**When** the same blob is opened again
**Then** the second open is served from cache and a hit is counted

#### Scenario: LRU eviction and expiry

**Given** two entries exceed the byte budget
**When** the second entry is inserted
**Then** the oldest-access entry is evicted and eviction is counted

#### Scenario: Corrupt bytes never cached

**Given** bytes whose hash does not match the key
**When** `Put` is called
**Then** the cache rejects the entry

### Requirement: Bounded cache advertisement and cache-aware selection

Gossip `MsgCache` SHALL encode at most 8 fixed-width 64-byte hex hashes and
SHALL reject malformed/oversized payloads with `EBADMSG`. Peers SHALL store the
last advertisement. Load-redirect candidate selection SHALL prefer a healthy
placement peer advertising the hash while retaining alive, fresh, healthy,
less-loaded, cooldown, and one-hop constraints.

#### Scenario: Advertisement round trip and bounds

**Given** two valid 64-hex hashes
**When** encoded and decoded
**Then** the same hashes are returned; extra entries truncate to 8 and malformed
payloads return `EBADMSG`

#### Scenario: Cached advertiser preferred

**Given** two healthy placement peers where the higher-load peer advertises the
requested hash
**When** the local node is saturated
**Then** the advertised peer is selected

### Requirement: Persistent client cache with validation

`[client_cache]` SHALL default disabled (`max_bytes=8388608`,
`ttl_seconds=86400`; `dir` defaults to the user cache directory). When enabled,
`Download` SHALL check a per-tenant keyed file before dialing, verify payload
hash against `contentHash`, remove corrupt/expired entries and fall back to the
server, decrypt hits into a bounded buffer, and write entries atomically with
oldest-mtime eviction. OPRF mode SHALL disable the client cache.

#### Scenario: Persistent hit across restart

**Given** a stored verified payload
**When** a fresh configuration with the same directory looks up the entry
**Then** the payload is returned as a hit

#### Scenario: Corrupt or expired entry falls back

**Given** a cache file whose bytes no longer match the hash or whose mtime is
past TTL
**When** looked up
**Then** the entry is removed, counted, and misses so the server path runs

#### Scenario: Bounded eviction and tenant isolation

**Given** entries exceed the byte budget or a different tenant looks up
**When** store/lookup runs
**Then** the oldest entry is evicted and cross-tenant lookup misses

### Requirement: Telemetry

The server SHALL emit `momo_read_cache_hits_total`,
`momo_read_cache_misses_total`, `momo_read_cache_evictions_total`,
`momo_read_cache_entries`, and `momo_read_cache_bytes`, plus an optional
`/health/detailed` `read_cache` block omitted when disabled. The client SHALL
expose `GetClientCacheStats` counters.

#### Scenario: Metrics and health reflect cache state

**Given** an armed cache with counters
**When** metrics are scraped and health is read
**Then** all five series and the health block reflect the counters

#### Scenario: Disabled cache omitted

**Given** no armed cache
**When** health is read
**Then** `read_cache` is omitted and series render zero
