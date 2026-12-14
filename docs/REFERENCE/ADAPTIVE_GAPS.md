# Adaptive Gaps: Hardcoded Values Inventory

**Status:** Living inventory for the adaptive-systems effort ([#1403](https://github.com/alsotoes/momo/issues/1403))
**Related:** [`ADAPTIVE_SYSTEMS.md`](../CORE/ADAPTIVE_SYSTEMS.md), [`DESIGN_PRINCIPLES.md`](../CORE/DESIGN_PRINCIPLES.md), [`STANDARDS.md`](../CORE/STANDARDS.md).

This page records which source-level values have been unfrozen, which remain,
and why each one matters. It exists so the same survey does not have to be
redone for every change.

Decision rules (from #1403):

- Default-preserving: absent configuration keeps the historical behavior.
- Security, protocol byte sizes, and durability barriers never adapt.
- Learned or derived values stay bounded by explicit floors and ceilings.
- One change per value family; do not bundle unrelated dials.

---

## 1. Implemented

| Area | Change | What became adaptive/configurable |
| --- | --- | --- |
| Shared learner | `adaptive-knobs-foundation` | EWMA learner with clamps, min samples, NaN/Inf rejection; metrics learner migrated. |
| Config unfreeze | `unfreeze-config-v1` | Homeostasis interval; rebalance saturation/probe/budget keys. |
| Placement | `capacity-aware-placement` | Per-node weights, drain, bounded placement pass, dry-run. |
| Object size | `max-object-size-v1` | `[storage] max_object_size` (1 GiB default, 5 TiB ceiling) with S3 PUT/part ceilings. |
| Outbound network | `configurable-outbound-timeouts` | `[server] dial_timeout`, `idle_timeout`, threaded through factory and metrics broadcast. |
| Admission | `homeostasis-thresholds-v1` | Watermarks and throttle limits (80/90 → 50%/25% defaults). |
| Replication wait | `forward-deadline-v1` | Size-aware forwarding deadline (base + size/rate, capped). |
| P2P transport | `p2p-timeouts-v1` | `[p2p] write_timeout` / `read_timeout`; QUIC honours `dial_timeout`. |
| Housekeeping | `housekeeping-cadence-v1` | Audit prune = retention/2 (10m–24h); multipart reap = TTL/2 (1m–10m). |
| Native protocol deadlines | `native-control-timeouts-v1` | `[server] native_control_timeout` / `native_operation_timeout` for `momo-tcp`/`momo-quic`; native copy uses progress-aware `idle_timeout` instead of the `5 s + 1 s/MB` heuristic. |

---

## 2. Remaining candidates

Ordered by expected operational impact, not effort.

### 2.1 Metadata-hint replay interval (5 min)

- **Where:** `src/server/version_replication.go`.
- **Risk:** after a lost hint, convergence waits up to five minutes regardless of how short the metadata cache TTL is.
- **Precedent:** DNS negative caching and Redis active-expire sweep both scale with the TTL they enforce.
- **Recommendation:** derive from the metadata cache TTL once it is implemented, or expose `[momofs] metadata_hint_replay` with the current default. Keep a floor to avoid a busy loop.
- **Trigger:** metadata cache/TTL work (#1323 follow-up).

### 2.2 Replication clock-skew guard (10 min)

- **Where:** `src/server/replication_state.go`.
- **Risk:** nodes with poor NTP reject otherwise valid mode changes; loosening it accepts stale updates.
- **Precedent:** distributed leases and TSO systems treat clock error as a correctness input, not a tunable preference.
- **Recommendation:** keep it fixed; expose the observed skew and refusal count as telemetry so operators can fix time sources instead of weakening the guard.
- **Trigger:** observability work, not a config change.

### 2.3 S3 request-header timeout (10 s)

- **Where:** `src/transport/s3_communicator.go` (`s3ReadHeaderTimeout`).
- **Risk:** slow external clients or high-latency links can fail before the body starts; a longer value weakens slowloris protection.
- **Precedent:** nginx `client_header_timeout`, Apache `RequestReadTimeout` — configurable but bounded.
- **Recommendation:** add a bounded `[s3] read_header_timeout` (for example 1–60 s) or derive from the handshake timeout. Never remove the deadline.
- **Tracking:** [#1436](https://github.com/alsotoes/momo/issues/1436), `openspec/changes/s3-quic-timeouts-v1/`.
- **Trigger:** external-client compatibility report.

### 2.3b QUIC listener accept timeout (30 s)

- **Where:** `src/transport/communicator.go` (`quicAcceptTimeout`).
- **Risk:** a stalled accept blocks the listener goroutine with no operator control; raising the bound holds resources longer on idle attempts, while lowering it rejects slow handshakes sooner.
- **Precedent:** server accept and stream-open timeouts are bounded and configurable alongside outbound dial timeouts.
- **Recommendation:** add `[server] quic_accept_timeout` (default 30 s, valid 1–300 s) for connection and stream acceptance in `QUICListener.Accept`, covering native and S3 QUIC listeners.
- **Tracking:** [#1436](https://github.com/alsotoes/momo/issues/1436), `openspec/changes/s3-quic-timeouts-v1/`.
- **Trigger:** completing protocol deadline configuration with #1436.

### 2.4 Connection-capacity model (4 MiB per connection, 10k clamp)

- **Where:** `src/server/concurrency.go` (`EstimatedPerConnRAMBytes`, `MaxConcurrentConnections`).
- **Risk:** memory-rich hosts are under-provisioned; buffer-heavy workloads can exceed the estimate. The configured `max_concurrent_connections` currently bounds replication, not admission.
- **Precedent:** Envoy overload manager and Kubernetes kubelet size limits from observed resource use, not a constant.
- **Recommendation:** derive the estimate from the actual streaming buffer configuration and expose the probe result (capacity and basis) as telemetry. Do not silently raise the clamp without measurement.
- **Trigger:** admission-capacity tuning request or measured mis-provisioning.

### 2.5 Runtime gossip/SWIM reconfiguration (Phase 4)

- **Where:** `src/p2p/gossip.go` reads `cfg` from every loop; values are fixed at boot.
- **Risk:** changing heartbeat/suspicion/fanout requires a restart and a full membership re-convergence.
- **Precedent:** Consul/Serf support runtime tuning via an atomic configuration snapshot.
- **Recommendation:** introduce an atomic tunables snapshot with clamps, then allow reload; keep intervals and suspicion multipliers bounded and observable.
- **Trigger:** Phase 4 of #1403.

### 2.6 Explicitly not adaptive

- `MaxPeersInHeartbeat`, protocol payload/field sizes, signature and hash lengths: security and wire-format bounds.
- `maxReplicationClockSkew`: correctness guard (see 2.2).
- Durability barriers (`fsync` semantics): never traded for throughput automatically.
- Replication quorum: operator intent, not a learned value.

---

## 3. How to add a value here

1. Check whether the value is policy, protocol, or safety. Only policy is a candidate.
2. Choose derived-with-bounds over a new key when an existing setting already expresses the intent (TTL, retention, object size).
3. Keep the historical value as the default; prove it with a test.
4. Record the precedent, the failure mode, and the trigger for revisiting.
5. Update this table and link the OpenSpec change.
