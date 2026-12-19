---
title: "A Cache Is a Hint, Not a Replica"
date: "2026-12-19T00:00:00Z"
draft: false
post_type: architecture
tags:
  - cache
  - p2p
  - clients
  - memory
categories:
  - p2p
summary: "Add an opt-in bounded server read cache, bounded gossip cache advertisements used only to prefer a healthy placement peer, and an optional hash-verified persistent client cache with TTL, LRU eviction, and corrupt/stale fallback."
artifacts: [{type: spec, path: openspec/changes/cooperative-cache-v1}, {type: adr, path: docs/adr/0117-cooperative-cache-v1.md}, {type: issue, id: "1466"}]
related: ["104-cold-data-from-access-heat", "105-load-redirect-one-verified-hop", "107-compress-before-encrypt"]
difficulty: "intermediate"
pattern: "cache-as-hint"
teaches:
  - "Why blob caches stay outside metadata, placement, and durability accounting"
  - "How bounded gossip advertisements improve cache-aware peer selection"
  - "How a persistent client cache validates and falls back safely"
---

A cache makes hot reads cheap, but a cache that pretends to be a replica makes
durability lies. That distinction guided the cooperative cache work: make
verified bytes faster to read without changing which nodes own data or how many
copies must survive failure.

## The Real Problem

Before this change, a read either opened the local blob or, with load
redirection, streamed one verified hop from a placement peer. There was no
bounded in-memory copy for hot objects, peers could not advertise cached
hashes, and the client had no persistent cache across restarts. Repeated hot
reads paid disk or network costs every time.

## The Tempting Wrong Answer

**Count the cache as a replica.** Tempting because a cache holds real bytes,
but scrub, GC, rebuild, and placement would then treat a hint as durability.
A cache eviction would look like data loss.

**Advertise every cached hash.** Unbounded advertisements let one node force
neighbours to store huge lists and blur into a metadata channel.

**Trust a cached file blindly.** A corrupt, stale, or wrong-tenant cache entry
must never be served or bypass the server's auth and tenant ACL checks.

## The Solution

### Bounded server read cache

`[cache]` is optional and disabled by default (`max_bytes=8388608`,
`ttl_seconds=60`). When armed, `CASStore.openVerifiedBlob` serves a hit before
the local or redirected path. Entries are populated only when a read completes
cleanly and the bytes re-derive the content hash; partial reads, errors, and
corrupt bytes are discarded. Eviction is deterministic LRU by last access,
expired entries miss, and quarantine/drop clears the entry. The cache never
appears in metadata, placement, scrub, GC, rebuild, or replication accounting.
Telemetry: `momo_read_cache_*` counters/gauges and an optional
`/health/detailed` `read_cache` block.

### Bounded cache advertisement

When the read cache is enabled, gossip advertises at most eight fixed-width
64-byte hex hashes in a bounded `MsgCache` RPC (payload ≤ 520 bytes; malformed
counts, lengths, or non-hex ids are rejected with `EBADMSG`). Peers keep the
last advertisement. Load-redirect candidate selection prefers a healthy
placement peer that advertises the requested hash, but still requires the
target to be alive, fresh, healthy, less loaded, not in cooldown, and within
the one-hop/placement boundary. Advertisement is a selection hint only; it
never widens trust or durability.

### Persistent client cache

`[client_cache]` is optional and disabled by default (`max_bytes=8388608`,
`ttl_seconds=86400`; `dir` defaults to the user cache directory). Download
checks a per-tenant keyed cache file before dialing, validates the raw wire
payload against the content hash, decrypts hits into a bounded buffer before
writing output, and falls back to the server on corrupt, expired, or missing
entries. New entries are written atomically (temp+rename) and evict the oldest
entries within the byte budget. OPRF mode disables the cache because the dedup
hash is over plaintext while the wire payload is ciphertext. Cache keys include
tenant identity; a miss always goes through the normal server handshake, so
the cache never bypasses auth or tenant ACLs.

## The Principle

> **Cache bytes may accelerate a read; they never claim durability or bypass
> authorization.** Bound memory and disk, verify content hashes on insert and
> hit, expire and evict deterministically, advertise only a bounded hint, and
> treat every corrupt or stale cache path as a miss that falls back safely.
>
> **Applies when**: reads are content-addressed, immutable, and cache entries
> can be validated cheaply.
> **Doesn't apply**: writes, placement/durability decisions, cross-tenant
> sharing, or unvalidated mutable objects.

## How We Verified

- Storage cache tests cover hit/miss, corrupt-byte rejection, deterministic
  eviction, TTL expiry counters, full-read population, quarantine clear, and
  disabled no-op.
- Gossip tests cover `MsgCache` round-trip, max-8 truncation, malformed payload
  `EBADMSG` rejection, and peer storage copy safety.
- Load-redirect tests cover preferring a healthy advertised peer while keeping
  the saturation/cooldown/placement rules.
- Client tests cover persistence across fresh config instances, corrupt entry
  removal and fallback signal, TTL expiry, tenant isolation, bounded eviction,
  and OPRF disable.
- Config tests cover defaults, valid overrides, and invalid bounds (`EINVAL`).
- Metrics/health tests cover populated and zero/omitted values.
- Build, vet, gofmt, linter, full tests, race tests, and documentation
  validators pass.

## What Could Go Wrong (Failure Modes)

- **Stale temperature model.** TTL bounds entry age; expired entries miss.
- **Corrupt cache file.** Hash verification rejects and removes it; the read
  falls back to the server.
- **Partial stream.** Population happens only on clean EOF after re-hashing;
  aborted reads are discarded.
- **Memory or disk blow-up.** Byte budgets cap cache size and entries larger
  than the budget are never cached; accumulation aborts at the cap.
- **OPRF mismatch.** Client cache is disabled under OPRF to avoid comparing a
  plaintext dedup hash against wire ciphertext.

## When NOT to Use This

Do not enable server caching on memory-constrained nodes with multi-megabyte
hot blobs, and do not rely on either cache for durability or for cross-tenant
sharing. Keep the default off until read locality and memory budgets are known.

## References / Dig deeper

- Specification: `openspec/changes/cooperative-cache-v1/`
- Architecture decision: `docs/adr/0117-cooperative-cache-v1.md`
- Sibling posts: [Cold Data From Access Heat](/blog/posts/104-cold-data-from-access-heat/), [Load-Aware Read Redirects With One Verified Hop](/blog/posts/105-load-redirect-one-verified-hop/)
- Protocol and config: `docs/REFERENCE/P2P.md`, `docs/ARCHITECTURE.md` (§4c-bis), `docs/GUIDES/CONFIGURATION.md` (`[cache]`, `[client_cache]`), `conf/momo.conf`
- Adaptive gaps: `docs/REFERENCE/ADAPTIVE_GAPS.md`
- Standards: [docs/CORE/STANDARDS.md](../CORE/STANDARDS.md)
- Code: `src/storage/read_cache.go`, `src/p2p/types.go`, `src/p2p/gossip.go`, `src/server/load_redirect.go`, `src/client/cache.go`, `src/client/client.go`, `src/common/config.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1466
