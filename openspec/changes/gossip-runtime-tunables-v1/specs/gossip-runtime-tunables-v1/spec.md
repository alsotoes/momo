# Bounded Runtime Gossip/SWIM Tunables Snapshot

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1449

Support bounded runtime tuning of gossip/SWIM timings and fanout via an atomic
snapshot, a protected admin reload endpoint, and active-value telemetry while
preserving defaults, membership, and wire compatibility.

## ADDED Requirements

### Requirement: Atomic gossip tunables snapshot with bounds

`Gossiper` SHALL hold an atomic `GossipTunables` snapshot containing
`HeartbeatInterval`, `SuspicionTimeout`, `Fanout`, `PingTimeout`,
`IndirectPingCount`, `Version`, and `Source`. `NewGossiper` SHALL initialize it
from `GossipConfig` (filling zero durations/counts from the historical defaults)
with version 1 and source `config`. `Tunables()` SHALL return a copy.

#### Scenario: Defaults initialize the snapshot

**Given** a gossiper built from `DefaultGossipConfig(1)`
**When** `Tunables()` is called
**Then** heartbeat is 1s, suspicion 5s, fanout 3, ping 500ms, indirect count 3
**And** version is 1 and source is `config`

#### Scenario: Zero config fields fall back to historical defaults

**Given** a gossiper built from `GossipConfig{LocalID: 1}`
**When** `Tunables()` is called
**Then** heartbeat/suspicion/ping/count use the default values
**And** the snapshot passes validation

### Requirement: Validated atomic patch application

`ApplyTunablesPatch(patch, source)` SHALL start from the current snapshot,
apply only provided (non-nil) fields, validate the complete candidate, and only
then store it atomically with version+1 and the source. Invalid bounds or values
SHALL return an error wrapping `syscall.EINVAL` naming the field and leave the
snapshot unchanged. An identical patch SHALL be a no-op (no version bump).

#### Scenario: Partial patch updates only provided fields

**Given** a gossiper with default tunables
**When** a patch sets heartbeat to 250ms and ping timeout to 100ms
**Then** heartbeat and ping timeout change, other fields stay unchanged
**And** version increments and source becomes the supplied source

#### Scenario: Out-of-bounds values are rejected without mutation

**Given** a snapshot at version 1
**When** a patch sets heartbeat to 1ms, suspicion to 0, fanout to 11, or
indirect count to 0
**Then** each returns `syscall.EINVAL` naming the field
**And** the snapshot values and version are unchanged

#### Scenario: Identical patch is a no-op

**Given** a snapshot with heartbeat 1s
**When** a patch sets heartbeat to 1s again
**Then** it returns nil and version does not change

#### Scenario: Concurrent readers and writers are race-free

**Given** multiple goroutines calling `Tunables()` and `ApplyTunablesPatch`
**When** patches alternate valid values
**Then** readers always observe a complete snapshot within bounds
**And** the race detector reports no data race

### Requirement: Loops and send paths use the live snapshot

Heartbeat, ping, and suspicion loops SHALL use a resettable timer that reacts
to tunables-change notifications so a changed heartbeat interval applies
without restarting goroutines or membership. Heartbeat, ping, indirect ping,
and suspicion paths SHALL read one snapshot per operation for fanout, timeouts,
and symptom thresholds. Existing `adaptiveTimeout(peerID)` behavior SHALL use
the snapshot's suspicion timeout base.

#### Scenario: Shortening heartbeat interval applies without restart

**Given** a running gossiper with a long heartbeat interval
**When** a valid patch shortens the heartbeat interval
**Then** a heartbeat is sent at the new cadence shortly after the patch
**And** the existing goroutines/membership are preserved

#### Scenario: Suspicion timeout patch changes adaptive base

**Given** a gossiper whose suspicion timeout is patched
**When** `adaptiveTimeout(peer)` is evaluated for an unknown or low-RTT peer
**Then** the new suspicion timeout is used as the floor/cap base

### Requirement: Protected admin reload endpoint

The admin listener SHALL expose `POST /reload-tunables` under
`requireMutationAuth`. The request body SHALL be bounded to 4 KiB, JSON-decoded
with unknown fields rejected, and applied via `ApplyTunablesPatch` with source
`admin`. Non-POST methods SHALL return 405; no gossiper/provider SHALL return
404; invalid payload/bounds SHALL return 400 with the error; unexpected errors
SHALL return 500.

#### Scenario: Valid patch returns 200 and updates tunables

**Given** a metrics server with a reload-tunables callback
**When** a POST with a valid JSON patch is sent on loopback
**Then** the callback runs, the gossiper snapshot updates, and 200 is returned

#### Scenario: Invalid payload returns 400

**Given** a POST body with unknown fields or out-of-bounds values
**When** `/reload-tunables` is called
**Then** 400 is returned and the snapshot is unchanged

#### Scenario: Disabled endpoint returns 404

**Given** no P2P gossiper/provider is installed
**When** `POST /reload-tunables` is called
**Then** 404 is returned

#### Scenario: Oversized body is rejected

**Given** a body larger than 4 KiB
**When** `POST /reload-tunables` is called
**Then** it is rejected without applying a patch

### Requirement: Tunables health block

The daemon SHALL install gossip tunables telemetry after bootstrap.
`/health/detailed` SHALL include a `gossip_tunables` object with heartbeat,
suspicion, and ping intervals in milliseconds, fanout, indirect ping count,
version, and source when a provider is installed, and omit it otherwise.

#### Scenario: Detailed health includes tunables

**Given** a collector with a populated gossip tunables provider
**When** `/health/detailed` is requested
**Then** the JSON contains `gossip_tunables` with intervals, fanout, count,
version, and source

#### Scenario: Detailed health omits block without provider

**Given** a collector without the provider
**When** `/health/detailed` is requested
**Then** the JSON does not contain `gossip_tunables`

### Requirement: Tunables Prometheus gauges

`/metrics` SHALL emit label-free gauges
`momo_gossip_heartbeat_interval_seconds`,
`momo_gossip_suspicion_timeout_seconds`,
`momo_gossip_ping_timeout_seconds`, `momo_gossip_fanout`,
`momo_gossip_indirect_ping_count`, and `momo_gossip_tunables_version`, zero
when no provider is installed.

#### Scenario: Metrics reflect provider and zero fallback

**Given** a provider with heartbeat 1s and version 2
**When** `/metrics` is scraped
**Then** `momo_gossip_heartbeat_interval_seconds 1.000000` and
`momo_gossip_tunables_version 2` are present
**Given** no provider
**Then** all six gauges are emitted as zero

### Requirement: Protocol compatibility and defaults

Runtime tuning SHALL NOT change wire framing, RPC payloads, peer IDs, or
membership protocol; it applies to the P2P control plane across listeners.
When the endpoint is unused, defaults and behavior SHALL match the boot
configuration.

#### Scenario: No wire change

**Given** any transport protocol
**When** tunables are reloaded at runtime
**Then** heartbeat/ping/ack/indirect payload encodings are unchanged
**And** existing peers remain in the membership set
