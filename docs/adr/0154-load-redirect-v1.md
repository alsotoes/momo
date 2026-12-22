# 0154-load-redirect-v1

## Status
Accepted

## Confidence
High

## Context
Gossip publishes bounded peer load summaries and R11 uses them for shed target
ranking, but read/request traffic never consumes peer load. Under skew, a
saturated node keeps serving reads locally while a healthy replica in the blob's
placement has capacity. Swarm cohesion (ADAPTIVE_SYSTEMS #11) also needs a
bounded relative-load rule so nodes align decisions with neighbours.

## Decision
- Opt-in load redirect configuration: The optional `[load_redirect]` section SHALL default to disabled with `local_disk_saturated=95`, `local_inflight_saturated=1000`, `cooldown_seconds=5`, `cohesion_ratio=2.0`, and `cohesion_min_peers=2`. Invalid values SHALL fail configuration load with `EINVAL` naming the offending key.
- Saturated local node redirects to a healthy placement peer: When enabled, the policy SHALL redirect only when the local node is saturated (disk or in-flight threshold) and an alive placement peer has a fresh healthy load report that is less loaded than local. Unknown, dead, stale, saturated, or out-of-placement peers SHALL NOT be chosen. Healthy local nodes SHALL NOT redirect, bounding chains to one hop.
- Cooldown and cohesion bounds: A per-peer cooldown SHALL block repeated redirects to the same peer for `cooldown_seconds`, bounded by daemon count. With cohesion enabled (`cohesion_ratio > 0`) and at least `cohesion_min_peers` fresh peer reports, local in-flight >= `cohesion_ratio` × peer median SHALL trigger redirect to a healthier placement peer and count a cohesion decision.
- Storage redirection with verification and fallback: `CASStore.openVerifiedBlob` SHALL invoke the optional redirect seam before the local path, stream verified bytes from the chosen peer, and fall back to the local/degraded path when fetch fails. Redirect failures SHALL NOT turn a readable blob into an error. Failure and success outcomes SHALL be reported.
- Telemetry and durable-neutrality: The daemon SHALL emit `momo_load_redirect_attempts_total`, `momo_load_redirect_successes_total`, `momo_load_redirect_fallbacks_total`, `momo_load_redirect_rejections_total`, and `momo_load_redirect_cohesion_total`, and an optional `/health/detailed` `load_redirect` block (omitted without provider). Redirection SHALL be read-only and SHALL NOT alter placement, durability, or writes.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/105-load-redirect-one-verified-hop.md

## References
- Issue: #1451
- PR: #1505
- Spec: `openspec/changes/load-redirect-v1/`
- Blog: docs/blog/posts/105-load-redirect-one-verified-hop.md

