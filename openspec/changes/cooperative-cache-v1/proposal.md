---
github_issue_id: 1466
github_issue_url: https://github.com/alsotoes/momo/issues/1466
github_issue_title: "feat(cache): add cooperative peer cache advertisement and persistent client cache"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, design, triage]
github_pr_id:
---
# Change: Cooperative Peer Cache and Persistent Client Cache

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1466 (business brief)
- https://github.com/alsotoes/momo/issues/1451 (load-aware redirection)
- https://github.com/alsotoes/momo/issues/1442 (access heat)
- https://github.com/alsotoes/momo/issues/1443 (read consistency)

## Why

Proxied blobs are cached in node memory, but peers cannot discover which node already holds a hot cached copy, and clients lose cache on restart. IPFS Bitswap cooperative caching and Lustre PCC suggest spreading hot reads and reusing disk cache safely. Cache copies must never masquerade as durable replicas or bypass auth/tenant checks.

## What Changes

- Phase 1 — cooperative peer cache: bounded gossip advertisement of cached blob hashes/capacity, cache-aware candidate selection using existing load/pheromone signals, deterministic expiry/eviction, metrics.
- Phase 2 — optional persistent client cache: local-disk cache validated by metadata version/ETag, bounded size, crash/restart reuse, corruption/version fallback; never serves unauthorized/tenant-crossed data.
- Explicit rule: cache entries are not replicas; scrub/rebuild/durability accounting ignores them; reads of cached bytes still verify content hash.
- Config default-preserving/off; bounded memory/disk; no cross-tenant sharing.

## Non-Goals

- Changing replication, CRUSH placement, or durability math.
- Cross-cluster cache federation or server-side compute.

## Impact

- **Principles**: Read From Any Node, Customer-Transparent Complexity; adaptive swarm/neuroplasticity models.
- **Performance**: hot-data reads spread across peers/cache; reduce primary replica load.
- **Security**: cache access remains subject to auth/tenant ACLs and integrity verification.
