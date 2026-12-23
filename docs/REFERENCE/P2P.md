# P2P Transport & Gossip Membership Protocol

## Overview

The `src/p2p` package implements a peer-to-peer transport layer with a gossip-based membership protocol for distributed cluster coordination. It enables Momo nodes to discover each other, track liveness, and disseminate membership information without relying on a central coordinator.

This module is the foundation for issue #248 (Gossip Membership, Scatter-Gather, Lease Consensus).

## Architecture

```
┌─────────────────────────────────────────────┐
│                  Gossiper                    │
│  ┌─────────────┐  ┌──────────────────┐      │
│  │ heartbeatLoop│  │  suspicionLoop   │      │
│  └──────┬──────┘  └────────┬─────────┘      │
│         │                    │                │
│  ┌──────┴────────────────────┴─────────┐    │
│  │          Transport (interface)       │    │
│  └──────────────────┬──────────────────┘    │
│                     │                        │
│  ┌──────────────────┴──────────────────┐    │
│  │          TCPTransport               │    │
│  │  ┌─────────┐  ┌──────────────────┐ │    │
│  │  │ acceptLoop│  │ handleConn/readLoop│ │    │
│  │  └─────────┘  └──────────────────┘ │    │
│  └─────────────────────────────────────┘    │
│                                              │
│  ┌─────────────────────────────────────┐    │
│  │            PeerMap                   │    │
│  │  peer1(alive) peer2(suspect) peer3  │    │
│  └─────────────────────────────────────┘    │
└─────────────────────────────────────────────┘
```

## Wire Format

All RPCs use a binary, length-prefixed frame format for zero-allocation encoding:

```
[4 bytes: total length] [1 byte: msg type] [4 bytes: from ID] [N bytes: payload]
```

**Safety limits:**
- `MaxPeersInHeartbeat = 256` — heartbeats are truncated to 256 peers to bound frame size.
- `maxPayloadSize = 1 MiB` — payloads exceeding 1 MiB are rejected to prevent memory exhaustion. Enforced in all `Decode*Payload` functions.

### Message Types

| Type | Value | Description |
|------|-------|-------------|
| `MsgHeartbeat` | 1 | Periodic heartbeat with sender's peer list |
| `MsgMembership` | 2 | Node join/leave announcement |
| `MsgSuspect` | 3 | Suspicion announcement about a peer |
| `MsgQuery` | 4 | Scatter-gather query request |
| `MsgQueryResponse` | 5 | Scatter-gather query response |
| `MsgLeaseRequest` | 6 | Lease acquisition request |
| `MsgLeaseGrant` | 7 | Lease grant acknowledgement |
| `MsgLeaseRelease` | 8 | Lease release broadcast |
| `MsgPing` | 9 | Direct ping for failure detection |
| `MsgAck` | 10 | Ack response to a ping |
| `MsgIndirectPing` | 11 | Indirect ping request via intermediary |
| `MsgOPRFEvalRequest` | 12 | Threshold-OPRF share evaluation request (RPC) |
| `MsgOPRFEvalResponse` | 13 | Threshold-OPRF share evaluation response (RPC) |
| `MsgPutMetadata` | 14 | Quorum metadata write request (R6) |
| `MsgPutMetadataResponse` | 15 | Quorum metadata write acknowledgement |
| `MsgResolveMetadata` | 16 | Metadata read request (correlated by request ID) |
| `MsgResolveMetadataResponse` | 17 | Metadata read reply with vector clock |
| `MsgReplicateMetadata` | 18 | Metadata replication / read-repair write |
| `MsgReplicateMetadataResponse` | 19 | Replication acknowledgement |
| *(20, 21 retired)* | — | Were a shard-scoped listing pair; removed because cluster-wide listing is scatter-gather's job. The numbers stay unused so the enum does not shift. |
| `MsgReplicateVersion` | 22 | Version-record replication (R10 follow-up) |
| `MsgReplicateVersionResponse` | 23 | Version-record acknowledgement |
| `MsgLoad` | 24 | Bounded load summary published with heartbeats (R11) |
| `MsgDeleteMetadata` | 25 | Metadata tombstone propagation (R6 v2) |
| `MsgDeleteMetadataResponse` | 26 | Tombstone acknowledgement |
| `MsgHeartbeatGzip` | 32 | Gzip-compressed `HeartbeatPayload`, sent only to peers that advertised `GossipCapHeartbeatGzip` (#1618) |

### Heartbeat Payload

```
[4 bytes: peer count] [for each peer: 4 bytes ID + 2 bytes addr len + addr bytes]
```

Maximum peers per heartbeat: `MaxPeersInHeartbeat = 256` (prevents CPU exhaustion via malicious packets).

Optional capability trailer (#1618), appended after the peer entries:

```
[4 bytes: magic "MCP1"] [4 bytes: capability bits]
```

Capability bits: bit 0 = `GossipCapHeartbeatGzip`. Older decoders ignore
trailing bytes, so the trailer is mixed-version safe; receivers learn a sender's
capabilities from it and store them on the peer record.

## Gossip Protocol

### Heartbeat Loop

Every `HeartbeatInterval` (default: 1s), the gossiper:
1. Selects up to `Fanout` random alive peers. When `fanout` is unset/`0`, it is
   **adaptive** (issue #825): `ceil(ln N)` for `N` alive peers, bounded to
   `[1, 10]`, so small clusters stay lean and large clusters converge faster. A
   positive `fanout` is a fixed override.
2. Encodes its current peer list as a `HeartbeatPayload` (with the capability
   trailer advertising `GossipCapHeartbeatGzip`)
3. Sends a `MsgHeartbeat` RPC to each selected peer that has not advertised
   `GossipCapHeartbeatGzip`, or a `MsgHeartbeatGzip` RPC to peers that have
   (#1618). Compression is attempted once per heartbeat when the encoded payload
   is at least `HeartbeatCompressThreshold` (256 bytes) and only used when the
   gzip result is smaller; `BestSpeed` bounds CPU cost. Decompression is capped
   at 1 MiB — malformed or oversized compressed payloads are rejected with
   `EBADMSG` and counted. Counters: `momo_gossip_heartbeat_compressed_total`,
   `momo_gossip_heartbeat_plain_total`, `momo_gossip_heartbeat_rejected_total`.

### Suspicion Loop

Every `HeartbeatInterval`, the gossiper checks all peers:
- **Alive → Suspect**: If `now - lastSeen > SuspicionTimeout` (default: 5s)
- **Suspect → Offline**: If `now - lastSeen > 2 * SuspicionTimeout`
- On transition to Offline, the `onLeave` callback is invoked

### RPC Handling

Received RPCs are processed by `HandleRPC`:
- `MsgHeartbeat`: Merge peer list into local PeerMap, invoke `onJoin` for new peers
- `MsgMembership`: Add announced peer to PeerMap, invoke `onJoin`
- `MsgSuspect`: Mark referenced peer as suspect if currently alive

## Panic Safety

All background goroutines (`heartbeatLoop`, `suspicionLoop`, `acceptLoop`, `handleConn`, `readLoop`, consumer loop) include `defer recover()` blocks that log the panic with a POSIX error constant (`syscall.EIO`). This follows Rule 37 (Unified Observable Panic Recovery).

## Configuration

Enable P2P in `momo.conf`:

```ini
[p2p]
enabled = true
gossip_port = 4450
gossip_interval = 1
suspicion_timeout = 5
fanout = 3
ping_timeout = 500
indirect_ping_count = 3
scatter_gather_timeout = 5
lease_timeout = 10
tls_cert_file = /etc/momo/p2p.crt
tls_key_file = /etc/momo/p2p.key
tls_ca_file = /etc/momo/p2p-ca.crt
```

P2P is **disabled by default** and coexists with the existing `Communicator` interface.

## TLS Encryption & Peer Authentication

The P2P transport supports **optional TLS encryption** and **mandatory peer ID authentication**.

### TLS (encryption)

Configure TLS under `[p2p]`:
- `tls_cert_file` — PEM certificate for this node
- `tls_key_file` — PEM private key for this node
- `tls_ca_file` — optional CA used to verify peer certificates

When `tls_cert_file` and `tls_key_file` are set, `TCPTransport` wraps its listener in `tls.NewListener` and dials via `tls.Dial`, negotiating TLS with a **minimum version of TLS 1.2**. When `tls_ca_file` is also set, **mutual TLS (mTLS)** is enforced via `ClientAuth = RequireAndVerifyClientCert`, where both the local certificate and each peer's certificate are validated against the CA pool (`RootCAs`/`ClientCAs`).

If TLS files are **not** configured, the node logs a `CRITICAL` warning that all P2P traffic is plaintext and falls back to plaintext operation — acceptable for dev/test only.

### Peer ID Authentication (AuthFunc)

Independent of TLS, every incoming connection is validated by an `AuthFunc`: `func(id int32) bool { return id >= 0 && int(id) < len(daemons) }`. The connecting peer's claimed ID must fall within the configured daemon set; otherwise the connection is rejected. This prevents peer-ID spoofing and injection of malicious gossip/membership messages. The server's `bootstrapP2P` passes both `TLSConfig` and `AuthFunc` into the `TCPTransportConfig`.

## Testing

### Unit Tests (`src/p2p/*_test.go`)

- `types_test.go`: RPC encode/decode, heartbeat payload encode/decode, edge cases
- `peer_map_test.go`: Add/Remove/Get, RandomPeers, concurrent access
- `tcp_transport_test.go`: Listen/Dial/Send/Broadcast, connection lifecycle, TLS (`TestTCPTransport_TLS`), peer auth (`TestTCPTransport_AuthFunc`)
- `gossip_test.go`: Heartbeat exchange, suspicion transitions, membership discovery
- `swim_test.go`: Ping/ack, indirect ping, adaptive RTT timeouts, RTT tracker EWMA, suspicion timeout
- `lease_test.go`: Lease acquire/release, no-peers edge case, lease expiry, quorum timeout
- `scatter_gather_test.go`: Scatter-gather query, large data handling, query payload encode/decode
- `integration_test.go`: 3-node cluster convergence, dynamic node join
- `benchmark_test.go`: RPC encode/decode, heartbeat encode/decode, peer map operations

Run with race detector:
```bash
go test -race -count=1 ./src/p2p/
```

### E2E Tests (`.github/scripts/test-e2e-p2p.sh`)

3-node process cluster verifying:
- Gossip convergence (all nodes discover each other)
- Failure detection (offline node marked suspect then offline)

```bash
make test-e2e-p2p
```

## SWIM Refinement

The gossip protocol extends the baseline heartbeat mechanism with SWIM-style failure detection: direct ping/ack, indirect pings, adaptive RTT-based timeouts, and suspicion restoration.

### Ping/Ack Protocol

Every `HeartbeatInterval`, the gossiper sends a `MsgPing` to one random alive peer. The peer responds with `MsgAck`. If the ack arrives within `PingTimeout`, the RTT is recorded. If no ack arrives, an indirect ping is initiated.

### Indirect Ping

When a direct ping to peer *T* times out, the gossiper selects up to `IndirectPingCount` random peers and sends each a `MsgIndirectPing` targeting *T*. Each intermediary forwards the ping to *T* and, if it receives an ack, forwards the ack back to the original requester. If no indirect ack is received, *T* is marked `SUSPECT`.

### RTT Tracking & Adaptive Timeouts

Per-peer RTT is tracked using an exponentially weighted moving average (EWMA, alpha=0.25). The suspicion timeout is adapted:

```
adaptive_timeout = max(SuspicionTimeout, min(RTT * 10, 5 * SuspicionTimeout))
```

### Phi-Accrual Failure Detection

SWIM's timeout detector remains the primary failure signal. An optional
phi-accrual detector (#1459) can additionally score inter-arrival times from
liveness contacts (heartbeat/ping/ack) over a bounded per-peer window:

- `[p2p] phi_accrual_mode`: `off` (default, no tracker, unchanged SWIM), `warn`
  (observe/counters only, no state changes), or `enforce` (additional
  suspicion trigger when phi exceeds the threshold).
- Bounds: `phi_window_size` 16–512 (default 100), `phi_min_samples` 2–64
  (default 8, must not exceed the window), `phi_threshold` 1–20 (default 8).
  Invalid values fail load with `EINVAL` naming the key.
- Hysteresis: after a phi-triggered suspicion, the per-peer latch clears only
  when phi drops below `threshold/2`, preventing post-recovery oscillation.
  Existing timeout transitions and ALIVE recovery paths are unchanged.
- Memory is bounded: at most 256 tracked peers and one fixed window each.
- Telemetry: `/health/detailed` `phi_failure_detector` block (mode/config,
  per-peer scores, threshold crossings/suspicions) and `/metrics`
  `momo_phi_score{peer="<id>"}`, `momo_phi_threshold_crossings_total`,
  `momo_phi_suspicions_total`, `momo_phi_enabled`.
- No wire changes; decisions are local so mixed-version clusters remain
  compatible. Use `warn` to evaluate latency/false positives before `enforce`.

### Runtime Tunables Snapshot

Gossip/SWIM timings and fanout are held in an atomic snapshot with version and
source metadata (#1449). Boot config initializes it (version 1, source
`config`); `POST /reload-tunables` on the admin listener (protected by
`[metrics] admin_token` or loopback-only, body capped at 4 KiB, unknown JSON
fields rejected) applies a partial JSON patch atomically:

```json
{"heartbeat_interval_ms": 250, "suspicion_timeout_ms": 3000, "fanout": 0}
```

Bounds: heartbeat 10 ms–60 s, suspicion 10 ms–10 m, ping 1 ms–1 m, fanout
0–10 (0 = adaptive), indirect ping count 1–10. Invalid values return `EINVAL`
and leave the snapshot unchanged; an identical patch is a no-op. Loops use
resettable timers and react to change notifications, so the heartbeat cadence
updates without restarting goroutines or resetting membership. `RTTAlpha` and
the adaptive `10×`/`5×` suspicion multipliers stay boot/code constants. Active
values are exported in `/health/detailed` (`gossip_tunables`) and as
`momo_gossip_heartbeat_interval_seconds`, `momo_gossip_suspicion_timeout_seconds`,
`momo_gossip_ping_timeout_seconds`, `momo_gossip_fanout`,
`momo_gossip_indirect_ping_count`, and `momo_gossip_tunables_version`.

- Falls back to `SuspicionTimeout` when no RTT data is available
- Scales with RTT for slower peers, capped at 5x the base timeout

### Suspicion Restoration

A peer in `SUSPECT` or `OFFLINE` state is restored to `ALIVE` when any of the following arrives:
- `MsgHeartbeat` from the peer
- `MsgPing` from the peer
- `MsgAck` from the peer

This prevents false positives during transient network partitions and enables recovery of formerly offline nodes without operator intervention.

### Message Types

| Type | Value | Description |
|------|-------|-------------|
| `MsgPing` | 9 | Direct ping to a peer |
| `MsgAck` | 10 | Ack response to a ping |
| `MsgIndirectPing` | 11 | Request to ping a target on behalf of another node |

### Ping Payload

```
[8 bytes: ping ID] [4 bytes: target ID] [8 bytes: timestamp unixnano]
```

### Configuration

```ini
[p2p]
ping_timeout = 500          # milliseconds
indirect_ping_count = 3     # peers to ask for indirect ping
```

## Metadata Catalog RPC (R6)

The metadata catalog is sharded over a consistent hash ring (256 shards, 150
vnodes per node). Writes, deletes and reads travel over the same peer transport
as the rest of the RPCs above; placement is computed locally from the cluster
map, so no coordinator is involved.

| Operation | Messages | Quorum / semantics |
|---|---|---|
| Put | `MsgPutMetadata` → `MsgPutMetadataResponse` | Fan-out to the shard's replica set; acknowledged at `W = M/2 + 1`. A partial write fails closed so the client retries (idempotent). The writer's vector clock advances on success. |
| Delete | `MsgDeleteMetadata` → `MsgDeleteMetadataResponse` | Tombstone fan-out at the same quorum. Replica-applied deletes skip the local delete hook, so propagation cannot loop. |
| Read | `MsgResolveMetadata` → `MsgResolveMetadataResponse` | Any replica may answer. The reader picks the dominating vector clock; genuinely concurrent clocks are broken deterministically (newest modtime, then greater hash) and logged. Stale replicas are repaired with the winner (`MsgReplicateMetadata`). A locally tombstoned name is never resolved from a replica. |
| List | *(no metadata RPC)* | Listing is **not** a metadata RPC: `S3Communicator.listFiles` uses the scatter-gather `GlobalList` seam (`SetGlobalLister`), which asks every peer for its local store list and merges/dedupes it. Without P2P it falls back to the local `CASStore.List()`. |
| Version records | `MsgReplicateVersion` → `MsgReplicateVersionResponse` | Per-object version records replicate to the object's data replica set so version listing/get/delete and lock checks agree on every holder. Best-effort, audit-logged. |

**Hinted handoff.** A replica that is down (or errors) while a write or delete
fans out misses the record. The coordinator stores the encoded RPC in `metadata_hints`
(keyed by peer + name), and replays it when SWIM reports that peer `ALIVE` again
(`ReplayMetadataHints`), deleting the hint only after the acknowledgement. A
periodic sweep (`ReplayAllHints`) also replays pending hints for peers that are
already ALIVE, covering a missed transition (a restart, or a hook installed after
the peer returned) so a hint cannot wait for an unrelated peer flap. The sweep
cadence is `[momofs] metadata_hint_replay_seconds` (default 300 s, valid
5–3600 s; #1446), and a per-peer in-flight guard prevents the ALIVE hook and
sweep from interleaving duplicate replays. Pending hints and the oldest hint
age are exported as `momo_metadata_hints_pending` and
`momo_metadata_hint_replay_lag_seconds`; `/health/detailed` includes an optional
`metadata_hints` block. Hints
expire after one hour and are capped at 4096 per peer (oldest pruned first); a
replayed record with an older vector clock is ignored, so replay is idempotent.
Hint storage failures are audited and never fail the caller: they weaken eventual
convergence only, not the durability of an already-acknowledged write.

Routing is enabled only when `[momofs] enabled=true` **and** `metadata_replication > 1`;
otherwise every node keeps its metadata local (single-node behaviour unchanged).
Requests carry a correlation ID and are bounded by an adaptive timeout (see
[Lease-Based Consensus](#lease-based-consensus) and the timeout note below).

## Load Summary (R11)

`MsgLoad` piggybacks on gossip whose base payload is 20 bytes:

```
[1B disk used %] [3B reserved] [4B in-flight requests] [4B replication queue] [8B sample timestamp]
```

When `[replication_order] gossip_aggregation=true` and the node has learned
stats, the payload appends a bounded mode-digest section (max 8 entries, 37
bytes each):

```
[1B entry count (0..8)] [entry: 1B mode | 8B latency_ns | 8B throughput |
8B success_rate | 8B error_rate | 4B samples]
```

The base form stays 20 bytes for old nodes and empty digests. Decoders reject
oversized counts or length mismatches with `EBADMSG`; encoders truncate to 8
entries. Each node stores the latest report per peer and exposes it to the
rebalance decision (`PeerLoad`), the `/metrics` exporter
(`momo_peer_disk_used_percent`, `momo_peer_inflight_requests`), the
gossip-driven shed-target ranking, opt-in load-aware read redirection (#1451),
and the metrics controller's replication-order
aggregation (which merges only per-peer sample deltas since the last snapshot).
Reports older than the sender's heartbeat are simply replaced; there is no
reconciliation because the signal is advisory.

### Load-aware read redirection and swarm cohesion (#1451)

When `[load_redirect] enabled=true`, `CASStore.openVerifiedBlob` may stream a
read from an alive, healthy replica in the blob's CRUSH placement instead of
the local disk. The policy redirects only when the local node is saturated
(`local_disk_saturated` / `local_inflight_saturated`) or, with
`cohesion_ratio > 0` and at least `cohesion_min_peers` fresh peer reports, local
in-flight is at least `cohesion_ratio` × the peer median. Peer reports must be
fresh (≤60s) and alive; dead/unknown/saturated/out-of-placement peers are
rejected. A per-peer cooldown (`cooldown_seconds`) blocks immediate repeats.
A healthy target does not redirect further, and storage attempts a single hop
then falls back to the local/degraded read on any Fetch failure, bounded by
verify-on-read. Redirects are read-only and never change placement or
durability. Telemetry: `momo_load_redirect_attempts_total`,
`_successes_total`, `_fallbacks_total`, `_rejections_total`, `_cohesion_total`,
plus the `/health/detailed` `load_redirect` block. Default `enabled=false`
preserves existing behavior.

### Replication-mode clock-skew telemetry

Mode-change propagation accepts an update only when its timestamp is newer than
the last applied one, and refuses timestamps more than ten minutes in the
future. That fixed guard is not configurable; instead each node records the
maximum observed future skew, the skew refusal count, and the last refusal
timestamp/sanitized source (#1447). The metrics exporter emits
`momo_replication_clock_skew_seconds`,
`momo_replication_clock_skew_refusals_total`, and
`momo_replication_clock_skew_last_refusal_timestamp_seconds` with no source
label (bounded cardinality); `/health/detailed` includes the
`replication_clock_skew` object with `last_refusal_source`. Fix lagging NTP on
the refusing node's peers rather than loosening the guard.

## Future Work

- Content-defined chunking and chunk-level deduplication follow-ups are tracked
  in the issue backlog (#1630).

---

## Scatter-Gather Queries

### Overview

The `ScatterGather` struct enables distributed queries across the cluster. When a node receives a list request, it broadcasts a `MsgQuery` RPC to alive peers, collects their responses within a timeout, and merges/deduplicates the results. Peer selection uses **quality-aware ordering** (issue #823): alive peers are ranked by EWMA RTT (`AliveByQuality`), so low-latency peers are contacted first and suspect/offline peers are excluded.

### Message Types

| Type | Value | Description |
|------|-------|-------------|
| `MsgQuery` | 4 | Scatter-gather query request |
| `MsgQueryResponse` | 5 | Scatter-gather query response |

### Query Types

| Query | Description |
|-------|-------------|
| `QueryList` | List all local files |
| `QueryGet` | Get metadata for a specific file |
| `QueryHas` | Check if a hash exists locally |
| `QueryDelete` | Delete a file by hash (requires lease consensus) |

### RPC Routing

Query RPCs are multiplexed on the existing `transport.Consume()` channel alongside gossip heartbeats. The `Gossiper.HandleRPC` routes `MsgQuery` and `MsgQueryResponse` to the `ScatterGather.HandleRPC` method.

### Server Integration

- `StorageQueryHandler` (in `src/server/query_handler.go`) implements `p2p.QueryHandler` over the local CAS store
- `ScatterGatherLister` adapts `ScatterGather` to the `transport.GlobalLister` interface
- When P2P is enabled, S3 `ListObjectsV2` and native list operations use scatter-gather to return a unified global directory
- Results are merged and deduplicated by content hash

### Configuration

```ini
[p2p]
scatter_gather_timeout = 5  # seconds
```

---

## Lease-Based Consensus

### Overview

The `LeaseManager` provides time-bound, self-expiring leases for destructive operations (deletes). A lease must be granted by a majority quorum of alive peers before the operation proceeds. Leases are kept in-memory and expire automatically. Quorum membership is selected with **quality-aware ordering** (issue #823): alive peers are ranked by EWMA RTT so low-latency peers are preferred, and suspect/offline peers are excluded.

### Message Types

| Type | Value | Description |
|------|-------|-------------|
| `MsgLeaseRequest` | 6 | Request a lease for a resource key |
| `MsgLeaseGrant` | 7 | Grant or deny a lease request |
| `MsgLeaseRelease` | 8 | Release a held lease |

### Protocol

1. **Acquire**: Node broadcasts `MsgLeaseRequest` to all alive peers
2. **Grant**: Each peer checks if the key is available (no active lease) and responds with `MsgLeaseGrant` (expiry > 0 = granted, expiry = 0 = denied)
3. **Quorum**: a majority of the **configured** cluster (`N/2 + 1`, where `N` is
   the daemon count), not of whichever peers happen to be reachable. A minority
   partition therefore cannot elect itself (split-brain prevention, #1148); when
   the controller has no configured cluster size it falls back to the legacy
   alive-peer heuristic. Cluster size is set from the daemon list during P2P
   bootstrap.
4. **Renew**: the holder re-sends the same lease ID with a later expiry. Peers
   accept it because the ID matches the current holder and deny any other holder,
   so a renew extends exclusivity instead of opening a gap (releasing and
   re-acquiring would let a competing node in between). This is what makes
   lease-based role election safe: the metrics-controller role renews at TTL/3.
5. **Release**: After operation completes, broadcasts `MsgLeaseRelease`
6. **Expiry**: Background loop cleans up expired leases every 500ms
7. **Failover**: when SWIM marks a peer `SUSPECT` or `OFFLINE`, the lease manager
   releases every lease whose quorum is no longer satisfied and broadcasts the
   release. Failover therefore follows the suspicion timeout (seconds) instead of
   the lease TTL (default 30s). Losing quorum releases all held leases and writes
   an AUDIT line; `momo_coordination_handoffs_total` and
   `momo_coordination_quorum_loss_total` count the events.

### Adaptive timeouts

Metadata RPC deadlines are `10×` the cluster's measured mean RTT, clamped to
`[500 ms, 10 s]`; an explicit `RPCTimeout` overrides, and an unknown RTT falls
back to the published 5 s default. The S3 delete lease honors `[p2p]
lease_timeout` (#1636); native deletes keep their operation timeout.

### Server Integration

- `LeaseAcquirerAdapter` adapts `LeaseManager` to the `transport.LeaseAcquirer` interface
- When P2P is enabled, S3 `DELETE` and native delete operations acquire a lease before proceeding
- If lease acquisition fails (quorum not reached), returns 503 Service Unavailable (S3) or error status (native)

### Configuration

```ini
[p2p]
lease_timeout = 10  # seconds; S3 delete lease duration (1..3600, #1636)
```

## OPRF Evaluation RPC

### Overview

Confidential dedup uses a threshold Oblivious PRF (OPRF): the client submits a blinded plaintext tag to a quorum of daemons, and each daemon applies its Shamir share of the OPRF secret before the client recombines the responses into a content key. When `oprf_threshold > 1`, a daemon cannot evaluate the OPRF alone and must gather the other shares via the P2P transport (`src/p2p/oprf_rpc.go`, `OPRFProvider`).

### Message Types

| Type | Value | Description |
|------|-------|-------------|
| `MsgOPRFEvalRequest` | 12 | Request a peer's Shamir share evaluation of a blinded tag |
| `MsgOPRFEvalResponse` | 13 | Response carrying a peer's share evaluation |

### Server Integration

- `OPRFProvider` registers handlers for `MsgOPRFEvalRequest`/`MsgOPRFEvalResponse` on the gossip transport alongside the SWIM and lease RPCs.
- Requires each daemon to have an `oprf_share` (and optionally `oprf_share_index`) configured in its `[daemon.N]` section.
- When fewer than `oprf_threshold` distinct daemons respond, the evaluation fails closed (no convergent fallback) and the operation is aborted.

## CAS Garbage Collection

The `src/storage` package implements reference-counted garbage collection for content-addressable blobs, with P2P delete propagation via scatter-gather.

### Reference Counting

- Each blob in the `objects` bucket stores an `ObjectMeta` struct: `{Size, RefCount, DeletedAt}`
- `Put` increments `RefCount` when the blob already exists (deduplication)
- `Delete` decrements `RefCount` and writes a tombstone
- When `RefCount` reaches 0, the blob is eligible for GC

### Tombstones

- A `tombstones` bucket maps `FileName -> deletion timestamp` (unix nano)
- Tombstoned entries are hidden from `List`, `Get`, and `GetBlobPath`
- Tombstones support **resurrection**: re-`Put` of a tombstoned name clears the tombstone
- `GetTombstones()` and `ApplyTombstone()` enable P2P tombstone exchange for eventual consistency

### GC Sweeper

- Background goroutine runs every `gc_interval` seconds (default 300 = 5 minutes)
- **Sweep orphaned blobs**: removes on-disk blob files and `objects` entries with `RefCount=0`
- **Sweep expired tombstones**: removes tombstones older than `tombstone_retention` (default 86400 = 24 hours)

### P2P Delete Propagation

- `QueryDelete` (type 4) is sent via scatter-gather to all peers when a delete occurs
- `ScatterGatherDeleter` adapts `ScatterGather` to the `transport.DeletePropagator` interface
- S3 `DELETE` and native delete handlers fan out deletes to all peers (best-effort)
- Each peer applies the delete locally, writing its own tombstone

### Backward Compatibility

- Legacy `objects` bucket entries (ASCII size only) are automatically migrated on read
- `decodeObjectMeta` detects the 24-byte binary format vs. legacy ASCII and falls back gracefully

### Configuration

```ini
[storage]
gc_interval = 300          # seconds (5 minutes)
tombstone_retention = 86400 # seconds (24 hours)
```

### Cooperative cache advertisement (`MsgCache`)

Nodes with the opt-in `[cache]` server read cache enabled advertise up to eight
cached 64-hex blob hashes in a bounded `MsgCache` RPC (type 29, payload
`[1B count][count × 64 bytes ASCII hex]`, max 520 bytes; malformed counts,
lengths, or non-hex ids are rejected with `EBADMSG`). The advertisement rides
the existing gossip load cadence and replaces the peer's previous advertisement.
Load-redirect candidate selection prefers a healthy placement peer that
advertises the requested hash while keeping alive, fresh-load, saturation,
cooldown, and one-hop constraints unchanged. Cache advertisements are a
selection hint only and never count as replicas or affect durability/placement.


### Metadata read quorum (#1443)

`ResolveMetadata` counts responses from the local replica and each remote
replica (transport timeout/error does not count; explicit not-found does) and,
when `[consistency] read_quorum` is `quorum` or `all`, requires strict majority
or every replica respectively. Shortfall returns `EIO`; `any` (default) accepts
any replica response. Repair of stale replicas and vector-clock/delete
semantics are unchanged.


### Metadata shard split routing (#1452)

`Ring` is versioned (`SplitState`) and supports `BeginSplit`/`CompleteSplit`/
`AbortSplit`. During migration `MigrationReplicas(key, M)` returns the deduped
union of old and pending shard replica sets (bounded to 2M), and the metadata
RPC provider uses that union for delete/prepareWrite/resolve so both rings
converge. `MaybeSplit` obeys threshold, max-shard cap, dry-run, and no-ops while
migrating.
