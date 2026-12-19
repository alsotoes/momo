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
| S3 and QUIC accept deadlines | `s3-quic-timeouts-v1` | `[s3] read_header_timeout` (10 s default, 1–60 s) for `s3-tcp`/`s3-quic` HTTP headers; `[server] quic_accept_timeout` (30 s default, 1–300 s) for QUIC listener connection and stream acceptance. |
| Replication order correctness | `replication-order-correctness-v1` | `[replication_order] observation_source` (`control_plane` default, `data_path` opt-in) and `unmeasured_latency_prior` (default 0.5); throughput bytes/sec, decaying p99, dynamic extrema, broadcast failure observation, dynamic downgrade order. |
| PrimarySplay feedback and guardrails | `primarysplay-feedback-guardrails-v1` | Trusted native-client PrimarySplay end-to-end feedback; `[replication_order] mode` (`off`/`warn`/`auto`), `min_score_delta`, `max_order_changes`, `order_change_window_seconds`, `sample_every_n`; active/rank/component/counter gauges. |
| Decentralized stigmergy | `swim-stigmergy-replication-order-v1` | `node_local_observation`, bounded SWIM gossip `gossip_aggregation` digest, `score_decay_seconds`/`score_decay_factor`, `size_buckets` contextual ordering, BoltDB `replication_mode_perf` persistence. |
| Replication-order runtime fixes | `replication-order-runtime-fixes-v1` | Live mode switch on reorder (`promotion_policy`), delta-only gossip merge, idle-only decay with optional canary keys, placement-accurate single-target PrimarySplay feedback, live size-bucket routing. |
| Peer-hop observation guards | `peer-hop-observation-fixes-v1` | Peer forwards keep negotiated mode (no contextual flip/under-replication), peer hops skip data-path observations, non-controllers record local PrimarySplay feedback under `node_local_observation`. |
| Contextual size-bucket gate | `contextual-size-routing-v1` | Rejects `size_buckets` at load when `replication_order` has no Chain/Splay; mixed orders keep buckets and emit one audit warning when PrimarySplay ignores them (#1482). |
| Replication clock-skew telemetry | `clock-skew-telemetry-v1` | Fixed ten-minute guard unchanged; max observed future skew, skew refusal count, last refusal timestamp/source in Prometheus and `/health/detailed` (#1447). |
| Metadata-hint replay cadence | `metadata-hint-replay-v1` | `[momofs] metadata_hint_replay_seconds` (default 300, range 5–3600), immediate ALIVE replay unchanged, per-peer replay serialization, pending-hint/replay-lag metrics and health (#1446). |
| Connection-capacity model | `connection-capacity-model-v1` | `[server] connection_capacity_model` (`fixed` default 4 MiB / `derived` buffer-based), capacity basis/clamps in `/health/detailed` + `momo_connection_*` gauges (#1448). |
| Gossip/SWIM runtime tunables | `gossip-runtime-tunables-v1` | Atomic snapshot for heartbeat/suspicion/ping timeouts, fanout, indirect ping count; protected `POST /reload-tunables`; `gossip_tunables` health + `momo_gossip_*` gauges; defaults and wire unchanged (#1449). |
| Phi-accrual failure detection | `phi-failure-detector-v1` | Opt-in `off`/`warn`/`enforce` phi streaming suspicion input with bounded window/threshold, threshold/2 hysteresis, evaluations, and `phi_failure_detector` health + `momo_phi_*` telemetry; default off and wire unchanged (#1459). |
| Access heat for cold shedding | `access-heat-v1` | `[rebalance] access_heat_enabled` arms a bounded 4096-bucket lock-free access-heat sketch; R11 shed/join ordering prefers cold blobs with oldest-write fallback, decay/clear on shed/GC, and `access_heat` health + `momo_access_heat_*` telemetry (#1442). |
| Load-aware read redirection + swarm cohesion | `load-redirect-v1` | `[load_redirect]` opt-in policy redirects reads on saturated nodes (or when local in-flight exceeds peer median × `cohesion_ratio`) to an alive, healthy, less-loaded placement replica; fresh reports, alive check, per-peer cooldown, one verified hop, local fallback, `load_redirect` health + `momo_load_redirect_*` telemetry; default off (#1451). |
| Cooperative server cache + persistent client cache | `cooperative-cache-v1` | `[cache]` arms bounded hash-verified in-memory read cache with TTL/LRU, `MsgCache` advertises max 8 hashes for cache-aware load-redirect preference, `momo_read_cache_*` + health; `[client_cache]` adds validated per-tenant persistent client cache with atomic writes, TTL, eviction, corrupt/stale fallback; caches are hints only, never replicas (#1466). |
| Automatic self-drain (apoptosis) | `auto-drain-v1` | `[auto_drain]` opt-in bounded health sampling (disk/memory/goroutines/read latency) with hysteresis, cooldown, fail-safe telemetry reset, draining state rejecting new writes while reads serve, placement drain + gossip `MsgDrain`, bounded migration and safe abort; `momo_auto_drain_*` + `auto_drain` health (#1450). |
| Tunable read quorum | `read-consistency-v1` | `[consistency] read_quorum=any|quorum|all` for metadata and blob reads; response/survivor counting, verified survivor hashes, `EIO` on shortfall/stale bytes; default any unchanged; EC K-read hook (#1443). |
| Unified background I/O QoS | `recovery-qos-v1` | `[recovery_qos]` shared scheduler: per-class ops/bytes token buckets, concurrency semaphore, cancellation-aware waits, foreground latency/disk pause with hysteresis; scrub/rebuild/rebalance integrated (rebalance pause/rate via shared scheduler, existing push cap retained), shutdown-cancel close channel, EC seam; `momo_recovery_qos_*` + health; default off (#1439). |
| Transparent compression at rest | `compression-at-rest-v1` | `[storage] compression=none|gzip`, level 1..9, min size; outermost wrapper compresses plaintext then encrypts, 16-byte header with raw fallback and bounded decompression; content hash/verify stay plaintext (#1426). |

---

## 2. Remaining candidates

Ordered by expected operational impact, not effort.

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
