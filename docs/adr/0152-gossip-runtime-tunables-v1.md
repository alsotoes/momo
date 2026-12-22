# 0152-gossip-runtime-tunables-v1

## Status
Accepted

## Confidence
High

## Context
Gossip and SWIM tunables (heartbeat interval, suspicion timeout, ping timeout,
fanout, indirect ping count) are read from boot config and stored immutably.
Changing any value requires restarting the daemon and full membership
reconvergence. Adaptive gap 2.5 / Phase 4 asks for bounded runtime tuning via an
atomic snapshot with a reload surface and active-value telemetry, preserving
defaults and wire compatibility.

## Decision
- Atomic gossip tunables snapshot with bounds: `Gossiper` SHALL hold an atomic `GossipTunables` snapshot containing `HeartbeatInterval`, `SuspicionTimeout`, `Fanout`, `PingTimeout`, `IndirectPingCount`, `Version`, and `Source`. `NewGossiper` SHALL initialize it from `GossipConfig` (filling zero durations/counts from the historical defaults) with version 1 and source `config`. `Tunables()` SHALL return a copy.
- Validated atomic patch application: `ApplyTunablesPatch(patch, source)` SHALL start from the current snapshot, apply only provided (non-nil) fields, validate the complete candidate, and only then store it atomically with version+1 and the source. Invalid bounds or values SHALL return an error wrapping `syscall.EINVAL` naming the field and leave the snapshot unchanged. An identical patch SHALL be a no-op (no version bump).
- Loops and send paths use the live snapshot: Heartbeat, ping, and suspicion loops SHALL use a resettable timer that reacts to tunables-change notifications so a changed heartbeat interval applies without restarting goroutines or membership. Heartbeat, ping, indirect ping, and suspicion paths SHALL read one snapshot per operation for fanout, timeouts, and symptom thresholds. Existing `adaptiveTimeout(peerID)` behavior SHALL use the snapshot's suspicion timeout base.
- Protected admin reload endpoint: The admin listener SHALL expose `POST /reload-tunables` under `requireMutationAuth`. The request body SHALL be bounded to 4 KiB, JSON-decoded with unknown fields rejected, and applied via `ApplyTunablesPatch` with source `admin`. Non-POST methods SHALL return 405; no gossiper/provider SHALL return 404; invalid payload/bounds SHALL return 400 with the error; unexpected errors SHALL return 500.
- Tunables health block: The daemon SHALL install gossip tunables telemetry after bootstrap. `/health/detailed` SHALL include a `gossip_tunables` object with heartbeat, suspicion, and ping intervals in milliseconds, fanout, indirect ping count, version, and source when a provider is installed, and omit it otherwise.
- Tunables Prometheus gauges: `/metrics` SHALL emit label-free gauges `momo_gossip_heartbeat_interval_seconds`, `momo_gossip_suspicion_timeout_seconds`, `momo_gossip_ping_timeout_seconds`, `momo_gossip_fanout`, `momo_gossip_indirect_ping_count`, and `momo_gossip_tunables_version`, zero when no provider is installed.
- Protocol compatibility and defaults: Runtime tuning SHALL NOT change wire framing, RPC payloads, peer IDs, or membership protocol; it applies to the P2P control plane across listeners. When the endpoint is unused, defaults and behavior SHALL match the boot configuration.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/102-gossip-tunables-without-restart.md

## References
- Issue: #1449
- PR: #1500
- Spec: `openspec/changes/gossip-runtime-tunables-v1/`
- Blog: docs/blog/posts/102-gossip-tunables-without-restart.md

