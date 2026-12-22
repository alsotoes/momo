---
github_issue_id: 1451
github_issue_url: https://github.com/alsotoes/momo/issues/1451
github_issue_title: "feat(server): add load-aware read/request redirection and swarm cohesion"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low]
github_pr_id:
---
# Change: Load-Aware Read Redirection and Swarm Cohesion

**PR:** https://github.com/alsotoes/momo/pull/1505

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1451 (tracking)
- https://github.com/alsotoes/momo/issues/1442 (bounded access heat sibling)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)

## Why

Gossip publishes bounded peer load summaries and R11 uses them for shed target
ranking, but read/request traffic never consumes peer load. Under skew, a
saturated node keeps serving reads locally while a healthy replica in the blob's
placement has capacity. Swarm cohesion (ADAPTIVE_SYSTEMS #11) also needs a
bounded relative-load rule so nodes align decisions with neighbours.

## What Changes

- `src/storage/rebuild.go`: optional `readRedirectSource` seam
  (`RedirectTarget`, `ReportRedirect`) checked by `openVerifiedBlob` before the
  local/degraded path. One redirect attempt only, verified Fetch stream,
  automatic local fallback on fetch failure (never turns a readable blob into an
  error).
- `src/server/load_redirect.go` (new): bounded `loadRedirectPolicy` using local
  load, fresh alive peer reports, and CRUSH placement membership. Redirects when
  local disk/inflight is saturated, or when cohesion is enabled and local
  in-flight is >= `cohesion_ratio` × fresh peer median (min reports). Target
  must be alive, healthy, in placement, and less loaded; per-peer cooldown is a
  bounded daemon-count slice. Healthy targets do not self-redirect, so hops are
  bounded to one.
- `src/server/rebuild_source.go`: `DaemonRebuildSource` implements the redirect
  seam; `SetRedirectPolicy` wires it from the daemon.
- `src/p2p/gossip.go`: `PeerAlive` health helper.
- `src/common/config.go`/`struct.go`: optional `[load_redirect]` config, default
  off: `enabled`, `local_disk_saturated` (95), `local_inflight_saturated`
  (1000), `cooldown_seconds` (5), `cohesion_ratio` (2.0), `cohesion_min_peers`
  (2); invalid values fail load with `EINVAL` naming the key.
- `src/server/daemon_runtime.go`: create the rebuild source when redirect is
  enabled; wire policy after P2P bootstrap; expose status.
- `src/server/metrics_exporter.go`: counters
  `momo_load_redirect_attempts_total`, `_successes_total`, `_fallbacks_total`,
  `_rejections_total`, `_cohesion_total`; optional `/health/detailed`
  `load_redirect` block (zero/omitted without provider).
- Tests: config defaults/bounds/invalid; policy healthy/saturated/unknown/dead/
  cooldown/cohesion/placement/single-node; storage redirect success, failed
  target local fallback, disabled no-report; metrics/health populated/zero;
  existing degraded/rebuild tests unchanged; `-race`, `goleak` where applicable.
- Docs: ADAPTIVE_GAPS, ADAPTIVE_SYSTEMS #11, ARCHITECTURE §4g-bis/§1261 stale
  text, P2P, CONFIGURATION `[load_redirect]`, conf/momo.conf; ADR via
  `make adr-sync`; blog post 105 with bidirectional related links and STANDARDS
  link.

## Non-Goals

- No wire/protocol redirect responses (native/S3 clients unchanged); no write
  redirection; no durability/placement change; no persistent policy state.
- No new dependency, no unbounded map, no change when disabled.

## Impact

Reads on a saturated node can be served by a healthier placement replica via
existing authenticated P2P Fetch with verify-on-read; failures fall back to
local/degraded reads. Default configuration is unchanged.
