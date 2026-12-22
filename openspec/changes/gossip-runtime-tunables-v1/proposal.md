---
github_issue_id: 1449
github_issue_url: https://github.com/alsotoes/momo/issues/1449
github_issue_title: "feat(p2p): support bounded runtime gossip/SWIM tunables snapshot"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low, design]
github_pr_id:
---
# Change: Bounded Runtime Gossip/SWIM Tunables Snapshot

**PR:** https://github.com/alsotoes/momo/pull/1500

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1449 (tracking)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)

## Why

Gossip and SWIM tunables (heartbeat interval, suspicion timeout, ping timeout,
fanout, indirect ping count) are read from boot config and stored immutably.
Changing any value requires restarting the daemon and full membership
reconvergence. Adaptive gap 2.5 / Phase 4 asks for bounded runtime tuning via an
atomic snapshot with a reload surface and active-value telemetry, preserving
defaults and wire compatibility.

## What Changes

- `src/p2p/tunables.go` (new): `GossipTunables` snapshot (intervals, fanout,
  indirect ping count, version, source), bounds validation, `GossipTunablesPatch`
  JSON patch, and `Err` wrapping `syscall.EINVAL` naming the field. Bounds:
  heartbeat 10ms–60s, suspicion 10ms–10m, ping 1ms–1m, fanout 0–10 (0 adaptive),
  indirect ping count 1–10.
- `src/p2p/gossip.go`: `Gossiper` stores `atomic.Pointer[GossipTunables]` plus a
  buffered change notification channel; `Tunables()` returns a copy;
  `ApplyTunablesPatch(patch, source)` validates the candidate first, stores
  atomically, bumps version, notifies loops, and no-ops when unchanged. The
  heartbeat/ping/suspicion loops use a resettable timer selecting on change
  notifications so a new heartbeat cadence applies without restarting
  goroutines or membership. Send/suspicion paths read one snapshot per
  operation. `RTTAlpha` stays boot-only; adaptive RTT multipliers stay code
  constants.
- `src/server/metrics_exporter.go`: optional gossip tunables provider,
  `/health/detailed` `gossip_tunables` block (intervals in ms, fanout, indirect
  count, version, source), and label-free gauges
  `momo_gossip_heartbeat_interval_seconds`,
  `momo_gossip_suspicion_timeout_seconds`, `momo_gossip_ping_timeout_seconds`,
  `momo_gossip_fanout`, `momo_gossip_indirect_ping_count`,
  `momo_gossip_tunables_version` (zero without provider). Protected admin
  endpoint `POST /reload-tunables` (`requireMutationAuth`; bounded 4 KiB JSON
  body, unknown fields rejected) returns 404 when no gossiper is installed.
- `src/server/server.go` / `daemon_runtime.go`: `bootstrapP2P` also returns the
  gossiper; runtime installs tunables/reload providers and the patch callback.
- Tests: p2p snapshot defaults/version/source, valid/partial/invalid/no-op
  patches, bounds errors, concurrent reads/writes, loop cadence adaptation,
  suspicion timeout update, goleak; server endpoint/auth/400/404/405/body cap,
  patch decode/apply, health include/omit, metrics populated/zero.
- Docs: ADAPTIVE_GAPS 2.5/Phase 4, ARCHITECTURE, P2P.md, CONFIGURATION
  `[p2p]`/admin endpoint, conf/momo.conf; ADR via `make adr-sync`; blog post 102
  with bidirectional related links and STANDARDS link.

## Non-Goals

- No wire/framing change and no membership reset.
- No config-file SIGHUP reload (admin endpoint is the reload surface; secrets
  SIGHUP behavior unchanged).
- No change to boot `[p2p]` defaults or `RTTAlpha` / adaptive multiplier
  constants.

## Impact

Defaults unchanged when the endpoint is unused. Operators can POST a bounded
patch to `/reload-tunables` (token or loopback protected) to adjust gossip
timings/fanout without restart, and can inspect active values/version/source in
metrics and detailed health.
