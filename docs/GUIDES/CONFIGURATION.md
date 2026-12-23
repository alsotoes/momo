# Configuring Momo

This document provides a comprehensive guide to all the configuration options available in the `momo.conf` file. A valid configuration file is required for the Momo application to start.

## File Format

The configuration file uses a standard INI-style format. The parser is flexible and supports the following features:

-   **Sections:** Configuration keys are grouped into sections, denoted by `[section_name]`.
-   **Key-Value Pairs:** Each setting is defined as a `key = value` pair.
-   **Comments:** Lines beginning with `#` or `;` are treated as comments and are ignored.

## Configuration Sections

### [global]

This section contains cluster-wide settings that affect all daemons.

-   **`auth_token`**
    -   **Description:** A shared secret token used for authentication between clients and servers. All nodes in the cluster must share the same token. For S3-compatible protocols, this token is used as the AWS access key ID unless `s3_server_access_key`/`s3_server_secret_key` are configured (issue #656). Tokens longer than 64 bytes are rejected at startup. On the plaintext (non-challenge-response) native handshake, the client sends a UnixNano timestamp that the server validates within ±15 minutes to block replayed handshakes (issue #657).
    -   **Type:** String (exactly 64 bytes when null-padded; max 64 bytes)
    -   **Default:** None (required)
    -   **Example:** `a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0u1v2w3x4y5z6a1b2c3d4e5f6` <!-- notsecret -->

-   **`auth_backoff_delay`**
    -   **Description:** Base delay (in milliseconds) for the adaptive failed-auth backoff (issue #821). When **0** (default), auth throttling is disabled and authentication behaves exactly as before. When **> 0**, consecutive failed challenge-response handshakes from a single source grow the per-source rejection delay exponentially (factor 2, capped at 8s), and a source exceeding 5 consecutive failures is temporarily locked out. A successful authentication releases the source immediately. Applies to the `momo-tcp` and `momo-quic` data handshakes and the change-replication control channel.
    -   **Type:** Integer (milliseconds, `>= 0`)
    -   **Default:** `0` (disabled)

-   **`debug`**
    -   **Description:** When set to `true`, enables verbose debug logging for all daemons in the cluster.
    -   **Type:** Boolean (`true` or `false`)
    -   **Default:** `false`

- **`replication_order`**
    -   **Description:** A comma-separated list of integers that defines the sequence of replication strategies the polymorphic system can cycle through. The order determines the path of escalation and de-escalation based on system load.
    -   **Type:** Comma-separated list of integers (e.g., `3,2,1`)
    -   **Possible Values:** Each integer corresponds to a replication strategy:
        -   `1`: Chain Replication (0 -> 1 -> 2)
        -   `2`: Splay Replication (0 -> 1, 0 -> 2)
        -   `3`: Primary-Splay Replication (Client -> 0, 1, 2)
    -   **Default:** None (required)
    -   **Note:** Mode `0` (No Replication) is used internally by the cluster to signal the end of a replication sequence and should not be included in the configuration.


-   **`replication_factor`**
    -   **Description:** Defines the target number of physical copies (replicas) to maintain for every object in the cluster. Momo uses the CRUSH-lite algorithm to select this many distinct nodes for storage.
    -   **Type:** Integer
    -   **Default:** `3`
    -   **Logic:** If the cluster contains fewer than `replication_factor` nodes, the system will store as many copies as possible and log a warning (**Degraded Mode**).

-   **`minimum_durability_factor`**
    -   **Description:** The minimum achievable replica copy count the metrics-driven controller may select under load (issue #822). When **0** (default), the durability floor is disabled and the controller behaves exactly as before. When **> 0**, the controller refuses to automatically degrade to a replication mode whose achievable replica count (computed as `min(replication_factor, number_of_daemons)` for replicated modes, and `1` for `ReplicationNone`) falls below this floor — it holds the current higher-durability mode and logs the refusal instead of silently losing durability. Operator-driven mode changes via the change-replication control channel are not affected.
    -   **Type:** Integer (`>= 0`, and `<= replication_factor` when enabled)
    -   **Default:** `0` (disabled)

-   **`client_side_replication_modes`**
    -   **Description:** A comma-separated list of replication mode IDs that require a momo-aware client. External S3 clients (e.g., `aws-cli`) cannot perform these modes, so when such a client connects, the server downgrades to the next server-side mode in `replication_order` per connection.
    -   **Type:** Comma-separated list of integers
    -   **Default:** `3` (Primary-Splay)
    -   **Example:** `client_side_replication_modes=3`

-   **`polymorphic_system`**
    -   **Description:** When set to `true`, enables the polymorphic engine on the controller node — the `coordination/metrics-controller` lease holder when `[coordination] enabled=true`, otherwise daemon 0 — allowing the cluster to change replication strategies dynamically based on system load.
    -   **Type:** Boolean (`true` or `false`)
    -   **Default:** `false`

-   **`protocol`**
    -   **Description:** Defines the transport layer used for all intra-cluster and client-server communication.
    -   **Type:** String
    -   **Possible Values:**
        -   `momo-tcp`: High-performance raw TCP transport.
        -   `momo-quic`: Modern encrypted transport running over UDP utilizing TLS 1.3 and QUIC streams.
        -   `s3-tcp`: AWS S3-compatible REST API mapping over standard TCP.
        -   `s3-quic`: AWS S3-compatible REST API mapping over secure QUIC streams.
    -   **Default:** `momo-tcp` (if omitted, falls back to `momo-tcp` with a warning log)

-   **`tls_cert`**
    -   **Description:** Path to a PEM-encoded TLS certificate for the TCP-based protocols (`momo-tcp`, `s3-tcp`). When set together with `tls_key`, TCP connections are wrapped in TLS 1.2+ before any application data is exchanged. When empty, TCP connections use plaintext (backward compatible).
    -   **Type:** String (file path)
    -   **Default:** (none — plaintext TCP)

-   **`tls_key`**
    -   **Description:** Path to the PEM-encoded private key that pairs with `tls_cert` for TCP-based protocols.
    -   **Type:** String (file path)
    -   **Default:** (none — plaintext TCP)

-   **`ca_cert`**
    -   **Description:** Path to a PEM-encoded CA certificate used to verify QUIC peer certificates. QUIC peer verification defaults to strict: either `ca_cert` must be configured or `tls_insecure = true` must be explicitly set. This prevents accidental Man-in-the-Middle vulnerabilities.
    -   **Type:** String (file path)
    -   **Default:** (none — QUIC requires `tls_insecure = true` or a CA cert)

-   **`tls_insecure`**
    -   **Description:** When set to `true`, skips TLS certificate verification for QUIC and TCP TLS. Must be explicitly opted into; **not recommended for production**. When `false` (default), QUIC requires a valid `ca_cert` unless the peer is trusted by the system pool.
    -   **Type:** Boolean (`true` or `false`)
    -   **Default:** `false`

-   **`encryption_enabled`**
    -   **Description:** When set to `true`, enables end-to-end (E2EE) content encryption. All content is encrypted with AES-GCM-256 before storage/transfer, and the server becomes zero-knowledge — it stores ciphertext and opaque metadata without ever seeing plaintext. Requires a valid `encryption_key`.
    -   **Type:** Boolean (`true` or `false`)
    -   **Default:** `false`

-   **`encryption_key`**
    -   **Description:** The master encryption key used for E2EE, a 64-character hex-encoded 256-bit key. Required when `encryption_enabled = true`. Keys that are not 64 hex characters are rejected with `EINVAL` at startup.
    -   **Type:** String (64 hex characters)
    -   **Default:** (none — required when encryption is enabled)

-   **`encryption_tenant`**
    -   **Description:** The tenant identifier used for per-tenant key derivation via HKDF-SHA256. The master key is never used directly for content encryption; a tenant-specific key is derived as `HKDF-SHA256(masterKey, salt=nil, info=tenantID)`. Defaults to `"default"` when empty.
    -   **Type:** String
    -   **Default:** `default`

-   **`e2ee_key`**
    -   **Description:** Envelope E2EE (Phase 4): a client-held 256-bit key (64 hex characters) used to derive per-object content keys. The key is loaded by momo clients (`-e2ee-key` flag/`[global] e2ee_key`) and drives the native and `s3enc`/`s3dec` envelope paths. Must be 64 valid hex characters or startup fails with `EINVAL`. Mutually exclusive with `oprf_enabled` (they share the wire format's key-management slot, issue #780).
    -   **Type:** String (64 hex characters)
    -   **Default:** (none)

-   **`e2ee_key_id`**
    -   **Description:** Identifier for the envelope-E2EE key (issue #780). Defaults to `"default"` when empty. Ignored when `e2ee_key` is not set.
    -   **Type:** String
    -   **Default:** `default`

-   **`oprf_enabled`**
    -   **Description:** Enables **confidential dedup via a threshold Oblivious PRF (OPRF)**. When enabled, the client derives each file's content key from the plaintext dedup tag (`SHA-256(plaintext)`) through a threshold OPRF evaluated over a quorum of daemons. Identical plaintexts deduplicate to a single blob under `H(plaintext)` across tenants, while no single daemon can derive the content key offline because the OPRF secret is Shamir-split across the cluster. Content is still encrypted with AES-GCM-256 end-to-end. Designed to be used with `encryption_enabled = true` (the pairing is **not** enforced at config load — an OPRF-enabled client configured without encryption silently proceeds unencrypted rather than failing closed), and requires an `oprf_share` (and optionally `oprf_share_index`) on **every** `[daemon.N]` section, plus `[p2p]` enabled when `oprf_threshold > 1`. The operation fails closed (no convergent fallback) when fewer than `oprf_threshold` daemons respond.
    -   **Protocol availability:** OPRF confidential dedup is primarily a **native** capability: the native protocols (`momo-tcp`, `momo-quic`) perform the binary `ModeOPRFEval` (`'O'`) handshake, and a momo client with `oprf_enabled = true` dials a native transport for evaluation. The S3 gateway (`s3-tcp`, `s3-quic`) additionally exposes an RPC mirror of the evaluation at `POST /?momo-oprf-eval` (same wire layout, driven by `S3Communicator.SendOPRFEval`) so a config that sets `protocol` to an S3 value still functions; this mirror is **not a designed parity surface** — standard S3-ecosystem clients cannot perform OPRF. Requires `[p2p]` enabled when `oprf_threshold > 1` (peers evaluate their Shamir shares via P2P). A client that cannot perform OPRF evaluation (e.g. a stock `aws-cli` upload with `oprf_enabled`) still fails closed rather than silently falling back to a determinable content key.
    -   **Type:** Boolean (`true` or `false`)
    -   **Default:** `false` (must be set explicitly; not inferred from `encryption_enabled`)

-   **`oprf_threshold`**
    -   **Description:** The minimum number of distinct daemon OPRF share evaluations required to derive a content key. Must satisfy `1 <= oprf_threshold <= len(daemons)`. Values greater than `1` require the P2P transport to gather peer evaluations.
    -   **Type:** Integer
    -   **Default:** number of configured daemons (all)

-   **`write_quorum`**
    -   **Description:** The minimum number of replicas that must acknowledge a write before the client is told it succeeded (R3-C2, #931; enforced on the server-side forwarding path since #1323). The local store counts as one; every peer that returns a forwarding ACK counts as another. If the count falls short, the server withholds the ACK, so the client observes a failed write instead of a durability promise the daemon did not keep. A value above `1` requires a **server-side forwarding mode** (`1` = chain or `2` = splay) in `replication_order`; an order containing only client-side modes is a load error, because the client-side fan-out does not collect replica acknowledgements. Range: `1 <= write_quorum <= replication_factor`.
    -   **Type:** Integer
    -   **Default:** `1`
    -   **Note:** each replica's on-disk durability still depends on `[storage] durability` (`fsync` / `group-commit` / `none`). Quorum counts acknowledgements, not fsyncs; pair `write_quorum > 1` with `durability = fsync` when the requirement is "N copies on stable storage".

### [metrics] (required)

This section controls the behavior of the decentralized polymorphic system and the Prometheus metrics exporter. **This section is mandatory** — the application will return an error if it is missing. The polymorphic system is only active if `polymorphic_system = true` in the `[global]` section. The Prometheus exporter is independent of the polymorphic system and can be used on its own.

-   **`interval`**
    -   **Description:** The interval in seconds at which each daemon samples its local CPU and memory metrics.
    -   **Type:** Integer
    -   **Default:** None (required)

-   **`min_threshold`**
    -   **Description:** The minimum free resource percentage, represented as a float. If free CPU or memory drops below this threshold, it triggers a move to a less robust replication strategy.
    -   **Type:** Float (e.g., `0.1` for 10%)
    -   **Default:** None (required)

-   **`max_threshold`**
    -   **Description:** The maximum used resource percentage, represented as a float. If used CPU or memory rises above this threshold, it also triggers a move to a less robust strategy.
    -   **Type:** Float (e.g., `0.9` for 90%)
    -   **Default:** None (required)

-   **`fallback_interval`**
    -   **Description:** The duration in seconds that the system must remain in a low-load state before it will attempt to switch back to a more robust replication strategy.
    -   **Type:** Integer
    -   **Default:** None (required)

-   **`prometheus_port`**
    -   **Description:** The port on which the Prometheus metrics exporter listens. When set to a positive value, the server starts an HTTP server on the specified port exposing `/metrics` (Prometheus-format text) and `/health` (returns `200 OK`) endpoints. The metrics server runs in a separate goroutine and does not share the accept loop or connection pool with the main daemon. All counters use `sync/atomic` — no locks, no external dependencies.
    -   **Type:** Integer
    -   **Default:** `0` (disabled)
    -   **Example:** `9100`

-   **`prometheus_bind_host`**
    -   **Description:** The default bind address (host/IP) for the `/metrics` and `/health` endpoints when an individual daemon does not set `[daemon.N] metrics_host`. Empty binds all interfaces (`:port`). Use this to scope the metrics endpoint to an admin/mgmt network or loopback instead of exposing it on the public data-plane interface.
    -   **Type:** String (host/IP)
    -   **Default:** (empty — all interfaces)
    -   **Example:** `127.0.0.1`

-   **`admin_token`**
    -   **Description:** Bearer token protecting the admin listener. When set, every request to `/metrics`, `/health/detailed`, `POST /reload-secrets`, and `POST /reload-tunables` must send `Authorization: Bearer <admin_token>`; `/health` stays open for liveness probes. When empty (default) read-only endpoints remain open, and the mutating endpoints are refused with `403` unless the listener is bound to loopback — so an unauthenticated reload path is never exposed off-box. `POST /reload-tunables` accepts a bounded (4 KiB) JSON patch for runtime gossip/SWIM tunables: `heartbeat_interval_ms` (10–60000), `suspicion_timeout_ms` (10–600000), `ping_timeout_ms` (1–60000), `fanout` (0–10, 0 = adaptive), `indirect_ping_count` (1–10); invalid values return `400` and leave the snapshot unchanged, and a daemon without P2P returns `404` (#1449).
    -   **Type:** String
    -   **Default:** (empty)
    -   **Example:** `admin_token=<long-random-secret>`

-   **`enable_latency_histograms`**
    -   **Description:** When `true`, arms the R5 phase 4 opt-in latency histograms — `momo_request_latency_seconds{operation="upload|download|delete|list"}` and `momo_replication_latency_seconds` — using atomic fixed-bucket counters. When `false` (default) there is **zero overhead** on the request path: no `time.Now()` captures and no bucket increments. The histograms are read at `/metrics` scrape time.
    -   **Type:** Boolean
    -   **Default:** `false`
    -   **Example:** `true`

    **Exported metrics:**

    | Metric | Type | Description |
    |---|---|---|
    | `momo_connections_total` | counter | Total connections accepted |
    | `momo_active_connections` | gauge | Current active connections |
    | `momo_uploads_total` | counter | Total file uploads |
    | `momo_downloads_total` | counter | Total file downloads |
    | `momo_deletes_total` | counter | Total file deletes |
    | `momo_replication_total` | counter | Total replication operations |
    | `momo_errors_total` | counter | Total errors |
    | `momo_bytes_uploaded_total` | counter | Total bytes uploaded (excludes dedup hits) |
    | `momo_bytes_downloaded_total` | counter | Total bytes downloaded |
    | `momo_uptime_seconds` | gauge | Server uptime in seconds |
    | `momo_goroutines` | gauge | Current goroutine count |
    | `momo_memory_alloc_bytes` | gauge | Allocated memory in bytes |
    | `momo_memory_sys_bytes` | gauge | System memory in bytes |
    | `momo_gc_runs_total` | counter | Total GC runs (Go runtime) |
    | `momo_build_info` | gauge | Build info (hostname label) |
    | `momo_replication_bytes_total` | counter | Total bytes replicated (R5) |
    | `momo_replication_failures_total` | counter | Total replication forwarding failures (R5) |
    | `momo_dedup_hits_total` | counter | Total content-addressable dedup hits (R5) |
    | `momo_blob_count` | gauge | Unique blobs in the CAS store, scrape-time (R5) |
    | `momo_stored_bytes_total` | gauge | Total logical bytes stored, scrape-time (R5) |
    | `momo_disk_used_bytes` | gauge | Disk bytes used in the data dir, scrape-time (R5) |
    | `momo_disk_free_bytes` | gauge | Disk bytes free in the data dir, scrape-time (R5) |
    | `momo_cas_gc_runs_total` | counter | CAS GC sweeps completed (R5) |
    | `momo_cas_gc_evicted_bytes` | counter | Bytes evicted by CAS GC (R5) |
    | `momo_cluster_peers` | gauge | Known P2P peers, scrape-time (R5) |
    | `momo_swim_alive_count` | gauge | ALIVE peers, scrape-time (R5) |
    | `momo_swim_suspect_count` | gauge | SUSPECT peers, scrape-time (R5) |
    | `momo_swim_offline_count` | gauge | OFFLINE peers, scrape-time (R5) |
    | `momo_swim_ping_latency_seconds` | gauge | Mean SWIM ping latency (EWMA), scrape-time (R5) |
    | `momo_leases_active` | gauge | Active leases held, scrape-time (R5) |
    | `momo_scatter_queries_total` | counter | Scatter-gather queries fanned out (R5) |
    | `momo_scatter_timeout_total` | counter | Scatter-gather timeout expiries (R5) |
    | `momo_request_latency_seconds` | histogram | Request latency by operation (opt-in, R5) |
    | `momo_replication_latency_seconds` | histogram | Replication latency (opt-in, R5) |
    | `momo_replication_clock_skew_seconds` | gauge | Max observed future skew on replication-mode updates (#1447) |
    | `momo_replication_clock_skew_refusals_total` | counter | Mode updates refused beyond the fixed ten-minute clock-skew guard (#1447) |
    | `momo_replication_clock_skew_last_refusal_timestamp_seconds` | gauge | Unix time of the last clock-skew refusal (#1447) |
    | `momo_metadata_hints_pending` | gauge | Pending metadata hints awaiting replay (#1446) |
    | `momo_metadata_hint_replay_lag_seconds` | gauge | Age of the oldest pending metadata hint (#1446) |
    | `momo_connection_capacity` | gauge | Admission connection capacity after clamps (#1448) |
    | `momo_connection_current_limit` | gauge | Current homeostatic admission limit (#1448) |
    | `momo_connection_active` | gauge | Active admitted connections (#1448) |
    | `momo_connection_estimated_ram_bytes` | gauge | Per-connection RAM estimate used by the capacity model (#1448) |
    | `momo_gossip_heartbeat_interval_seconds` | gauge | Active gossip heartbeat interval (#1449) |
    | `momo_gossip_suspicion_timeout_seconds` | gauge | Active gossip suspicion timeout base (#1449) |
    | `momo_gossip_ping_timeout_seconds` | gauge | Active gossip ping timeout (#1449) |
    | `momo_gossip_fanout` | gauge | Active gossip fanout, 0 = adaptive (#1449) |
    | `momo_gossip_indirect_ping_count` | gauge | Active indirect ping helper count (#1449) |
    | `momo_gossip_tunables_version` | gauge | Gossip tunables snapshot version (#1449) |
    | `momo_phi_enabled` | gauge | Whether phi-accrual failure detection is enabled (#1459) |
    | `momo_phi_score{peer}` | gauge | Current phi suspicion score per tracked peer (#1459) |
    | `momo_phi_threshold_crossings_total` | counter | Phi threshold crossings (#1459) |
    | `momo_phi_suspicions_total` | counter | Phi-triggered suspicion transitions (#1459) |
    | `momo_access_heat_enabled` | gauge | Whether bounded access-heat tracking is armed (#1442) |
    | `momo_access_heat_buckets_used` | gauge | Non-empty access-heat buckets (#1442) |
    | `momo_access_heat_observations_total` | counter | Read observations recorded by access heat (#1442) |
    | `momo_access_heat_evictions_hot_total` | counter | Shed blobs with observed heat (#1442) |
    | `momo_access_heat_evictions_fallback_total` | counter | Shed blobs with no observed heat (#1442) |
    | `momo_load_redirect_attempts_total` | counter | Read redirects attempted (#1451) |
    | `momo_load_redirect_successes_total` | counter | Read redirects served by peer (#1451) |
    | `momo_load_redirect_fallbacks_total` | counter | Read redirects that fell back locally (#1451) |
    | `momo_load_redirect_rejections_total` | counter | Read redirects declined by policy (#1451) |
    | `momo_load_redirect_cohesion_total` | counter | Read redirects triggered by swarm cohesion (#1451) |
    | `momo_read_cache_hits_total` | counter | Verified server read-cache hits (#1466) |
    | `momo_read_cache_misses_total` | counter | Server read-cache misses (#1466) |
    | `momo_read_cache_evictions_total` | counter | Server read-cache evictions (#1466) |
    | `momo_read_cache_entries` | gauge | Cached blobs (#1466) |
    | `momo_read_cache_bytes` | gauge | Cached bytes (#1466) |
    | `momo_auto_drain_triggers_total` | counter | Self-drain triggers (#1450) |
    | `momo_auto_drain_completed_total` | counter | Completed self-drains (#1450) |
    | `momo_auto_drain_aborted_total` | counter | Safely aborted self-drains (#1450) |
    | `momo_auto_drain_draining` | gauge | Current draining state 0/1 (#1450) |
    | `momo_auto_drain_consecutive_unhealthy` | gauge | Consecutive unhealthy samples (#1450) |
    | `momo_recovery_qos_paused` | gauge | Background work paused 0/1 (#1439) |
    | `momo_recovery_qos_throttled_total` | counter | Background waits throttled (#1439) |
    | `momo_recovery_qos_waits_total` | counter | Background scheduler waits (#1439) |
    | `momo_recovery_qos_active` | gauge | Active background slots (#1439) |

    **Prometheus scrape config:**
    ```yaml
    scrape_configs:
      - job_name: 'momo'
        static_configs:
          - targets: ['node1:9100', 'node2:9100', 'node3:9100']
    ```

    **Health check:**
    ```bash
    curl http://localhost:9100/health
    # Returns: OK
    ```

> **Persistence:** `momo.conf` is operator-owned input — the daemon never rewrites
> it. Whatever the node learns (replication mode, adaptive thresholds) is stored
> per node under the data directory and restored on restart; see
> [ARCHITECTURE §7b](../ARCHITECTURE.md#7b-state-persistence-and-what-survives-a-restart).
> `/health/detailed` exposes the learned state per node (#1287) and a
> `replication_clock_skew` block (#1447: max observed skew, refusal count, last
> refusal timestamp and sanitized source). The replication clock-skew guard is
> fixed at ten minutes and is intentionally not configurable: fix the time
> source on the offending node, do not weaken the guard. `/health/detailed` also
> includes a `metadata_hints` block (pending count, oldest timestamp, replay lag)
> when the storage stats provider supports it (#1446) and a `connection_capacity`
> block with the admission capacity basis (#1448). See
> [ADAPTIVE_GAPS](../REFERENCE/ADAPTIVE_GAPS.md).

### [server] — Network Deadlines (optional, #1149)

| Key | Default | Description |
|-----|---------|-------------|
| `handshake_timeout` | `10` (s) | Deadline for the protocol handshake. Raise for very slow links or heavily loaded nodes. |
| `metadata_deadline` | `60` (s) | Deadline for receiving object metadata after the handshake. Raise for very large metadata batches. |
| `max_concurrent_connections` | `1000` | Simultaneous replication connections accepted by the propagation server. This is the replication/propagation bound, independent of admission capacity (exposed as `replication_limit` in `/health/detailed` `connection_capacity`). |
| `connection_capacity_model` | `fixed` | Admission per-connection memory estimate: `fixed` (default) keeps the historical 4 MiB (`EstimatedPerConnRAMBytes`); `derived` (opt-in, #1448) sums bounded buffer allowances × 4 safety factor (clamped 512 KiB–16 MiB). Any other value fails load with `EINVAL`. Capacity remains clamped to 32–10000. |
| `homeostasis_interval` | `10` (s) | How often admission samples host CPU/memory to adjust the connection limit. Shorten for fast-moving load, lengthen to reduce sampling overhead. |
| `homeostasis_moderate_water` | `80` (%) | CPU or memory percentage above which the admission limit drops to `homeostasis_moderate_limit`. Raise on dedicated storage nodes; lower for shared or memory-tight hosts. |
| `homeostasis_critical_water` | `90` (%) | CPU or memory percentage above which the admission limit drops to `homeostasis_critical_limit`. Must be greater than the moderate water mark and at most 100. |
| `homeostasis_moderate_limit` | `50` (%) | Admission limit as a percentage of the probed connection capacity while above the moderate water mark. |
| `homeostasis_critical_limit` | `25` (%) | Admission limit as a percentage of capacity while above the critical water mark. Must be at most the moderate limit. |
| `replication_forward_timeout` | `30` (s) | Base deadline for replication forwarders to finish and ACK before the upload is reported failed. Raise for slow peers or large objects; absent keeps the historical 30 s. |
| `replication_forward_min_rate` | `10` (MiB/s) | Sizes the forwarding deadline by object size: `timeout + size / rate`, capped by `replication_forward_max_timeout`. `0` disables size scaling. |
| `replication_forward_max_timeout` | `600` (s) | Upper bound on the size-scaled forwarding deadline. Must be at least the base timeout. |
| `dial_timeout` | `10` (s) | Outbound TCP dial timeout for peer and replication connections. Raise for high-latency WAN links; lower to fail over faster. |
| `native_control_timeout` | `5` (s) | Read/write deadline for short native (`momo-tcp` / `momo-quic`) control operations. Raise for high-latency WAN links. Must be positive; absent keeps 5 s. |
| `native_operation_timeout` | `10` (s) | Deadline for longer native operations (OPRF evaluation/read, delete lease acquisition). Must be positive; absent keeps 10 s. |
| `quic_accept_timeout` | `30` (s) | Bound for `QUICListener.Accept` connection and stream acceptance on native and S3 QUIC listeners. Valid range 1–300; absent keeps 30 s. Lower rejects slow handshakes sooner; higher holds listener resources longer on idle accepts. |
| `idle_timeout` | `30` (s) | Rolling idle timeout on outbound connections and native communicators, and the progress-aware bound for payload copies. Lower detects dead peers sooner; raise for long quiet streams. |

Zero or absent values keep the historical defaults, so an existing config is
unchanged. The watermarks are ordered (`0 < moderate < critical <= 100`) and
the limits must satisfy `0 < critical_limit <= moderate_limit <= 100`; an
invalid combination fails at load. The replication forwarding deadline is
`max(base, base + size/min_rate)` capped by `max_timeout`; defaults keep small
objects at 30 s and let a 1 GiB object wait about 132 s.

Native protocol payload copies now use the rolling `idle_timeout` as a
progress-aware bound instead of the old `5 s + 1 s/MB` size heuristic: a copy
that keeps making progress survives, and a stalled copy fails after the idle
window.

### [coordination] — Metrics-Controller Election (optional, #1144)

Controls whether the polymorphic replication-mode controller is elected by lease
instead of pinned to node 0.

| Key | Required | Description |
|-----|----------|-------------|
| `enabled` | no | `true` makes every node campaign for the `coordination/metrics-controller` lease. The holder runs the controller and announces the mode it resumed from its persisted state; on loss it stands by without stopping the metrics loop. `false` (default) keeps the legacy node-0 behaviour. Requires `[p2p] enabled=true`. |
| `metrics_controller_lease_ttl` | no | Lease duration in seconds. Each node renews at one third of it; a holder that stops renewing is replaced after at most two missed renewals. Default `30`; must be positive. |
| `propagation_timeout` | no | How long a replication-mode broadcast waits for a peer acknowledgement, in seconds. Default `11`; must be positive. |

### [adaptive] (optional, #1145)

Self-tuning control-loop thresholds, disabled by default. When enabled, the
polymorphic metrics controller learns the node's utilisation baseline and raises
`[metrics] max_threshold` accordingly; the configured value is a floor, both
values are clamped (max 60–95%, min 20–60%), a 10-point gap is always kept, and
changes smaller than 5 points are ignored to prevent twitching.

-   **`enabled`** — Boolean, default `false`.
-   **`alpha`** — EWMA smoothing factor in (0,1]. Default `0.2`.
-   **`min_samples`** — Observations before learned values replace the configured
    pair. Default `30`.
-   **`persist_interval`** — Seconds between persistence writes of the learned
    values under `<data_dir>/adaptive.db`. Default `300`; `0` keeps them in
    memory only.

Exported as `momo_adaptive_max_threshold`, `momo_adaptive_min_threshold` and
`momo_adaptive_threshold_samples`.

### [replication_order] (optional, #1146)

> Progressive guide: [REPLICATION_ORDER reference](../REFERENCE/REPLICATION_ORDER.md)
> for the overview, behavior map, caveats and deep links; the complete key list
> and validation rules are below.

Self-tuning replication-mode ordering, disabled by default. When enabled, the
polymorphic metrics controller observes each mode's broadcast success rate and
measured propagation latency via an exponentially-weighted moving average and
re-ranks the replication-mode sequence so better-performing modes are tried
first — implementing the **Stigmergy** principle (local evidence produces global
order) without a central coordinator. Broadcast failures (including partial
failure) are recorded as failed observations. Throughput uses bytes/second;
p99 decays via EWMA with `alpha`; the best latency/throughput extrema are
recomputed dynamically across tracked modes. `ReplicationNone` is never placed
before any replicated mode (including `ReplicationPrimarySplay`), so durability
is never silently sacrificed. The durability floor
(`[global] minimum_durability_factor`) still applies to every move. With
`enabled=false` (the default), the static `[global] replication_order` is used
verbatim — zero behavioural change.

`mode` selects the rollout behaviour: `off` (default), `warn` (`observe_only`
alias), or `auto`. `warn` computes rankings, logs proposals, and exports gauges
without mutating the live switch order. Legacy `enabled=true` with no `mode`
maps to `auto`; explicit `mode` wins. Invalid modes fail loading with `EINVAL`.

`observation_source` selects what feeds the tracker. `control_plane` (default
when enabled) observes only synchronous mode-switch broadcasts. `data_path`
additionally observes completed controller-local uploads for the
server-coordinated modes `Chain` and `Splay` (success, latency, bytes), plus
trusted native-client `PrimarySplay` end-to-end feedback (latency, bytes,
acked/replicas). External S3 clients cannot inject feedback. `ReplicationNone`
is excluded. With `node_local_observation=true` every node records local
observations and `gossip_aggregation=true` forwards bounded per-mode digests to
the controller. The client sends PrimarySplay feedback only to its initial
target daemon; when the controller is elected elsewhere, a non-controller node
records it locally only if `node_local_observation=true` (otherwise it is
ignored without error — see [REPLICATION_ORDER caveats](../REFERENCE/REPLICATION_ORDER.md#boundaries-and-caveats)).

Guardrails: `min_score_delta` (default `0.05`) is the hysteresis margin a
challenger must exceed to overtake an incumbent (`0` disables).
`max_order_changes` (default `3`) per `order_change_window_seconds` (default
`3600`) bounds accepted order changes (`0` disables the breaker).
`sample_every_n` (default `1`) records every Nth data-path observation; set to
`1` for benchmarks. When `size_buckets` is set, server-coordinated uploads use
`OrderForSize(meta.Size)` to choose `Chain`/`Splay`. Client-driven
`PrimarySplay` negotiates its mode before payload size is known, so buckets
never apply to it: configurations whose `[global] replication_order` has no
server-side mode (`Chain` or `Splay`) are rejected at load with `EINVAL`, while
mixed orders stay valid and emit one `AUDIT:` warning when a PrimarySplay upload
ignores buckets (#1482). Promoted top modes switch live under `promotion_policy=promote_top`
(default); idle-only score decay and the optional canary hook prevent stale
samples and allow demoted modes to be probed again.

-   **`enabled`** — Boolean, default `false`.
-   **`reevaluate_seconds`** — Seconds between reordering computations.
    Default `600` (10 minutes); must be positive.
-   **`alpha`** — EWMA smoothing factor in (0,1]. Default `0.2`.
-   **`min_samples`** — Observations before a mode's score is considered
    reliable. Default `30`.
-   **`success_weight`** — Weight of the success-rate component (0..1).
    Default `0.4`.
-   **`latency_weight`** — Weight of the inverse-latency component (0..1).
    Default `0.3`.
-   **`throughput_weight`** — Weight of the throughput component (0..1).
    Default `0.2`.
-   **`error_weight`** — Weight of the error-rate component (0..1).
    Default `0.1`. The four weights must sum to `1`.
-   **`observation_source`** — `control_plane` (default) or `data_path`.
    `data_path` records completed controller-local `Chain`/`Splay` uploads with
    mode, success, latency, and bytes; invalid values fail loading with
    `EINVAL`.
-   **`unmeasured_latency_prior`** — Neutral latency score (0..1) used before a
    mode has latency samples. Default `0.5`; values outside `[0,1]` fail
    loading with `EINVAL`.
-   **`mode`** — Rollout mode: `off`, `warn` (`observe_only` alias), or `auto`.
    Default `off`; legacy `enabled=true` maps to `auto`.
-   **`min_score_delta`** — Hysteresis margin in `[0,1]`. Default `0.05`.
-   **`max_order_changes`** — Accepted order changes per window (`>= 0`).
    Default `3`; `0` disables.
-   **`order_change_window_seconds`** — Circuit-breaker window in seconds.
    Default `3600`.
-   **`sample_every_n`** — Record every Nth data-path observation (`>= 1`).
    Default `1`.
-   **`node_local_observation`** — Boolean, default `false`. When true every
    node records local `Chain`/`Splay` observations even if not the controller.
-   **`gossip_aggregation`** — Boolean, default `false`. Publishes a bounded
    per-mode digest in SWIM gossip load reports (max 8 entries) and merges each
    peer's newest digest into the controller tracker once per snapshot.
-   **`score_decay_seconds`** — Seconds between confidence decays; `0` disables.
-   **`score_decay_factor`** — Fraction in `(0,1]` applied per decay toward the
    neutral prior. Default `0.1`.
-   **`persist_interval_seconds`** — Persist tracker stats to
    `<data_dir>/replication_order.db` (`replication_mode_perf` bucket) at this
    interval; `0` keeps them in memory only.
-   **`size_buckets`** — Comma-separated strictly ascending positive byte
    thresholds for contextual `OrderForSize(size)` ranking; empty = one bucket.
    Requires a server-side forwarding mode (`Chain` or `Splay`) in
    `[global] replication_order`; orders without one fail loading with `EINVAL`.
-   **`promotion_policy`** — `promote_top` (default) switches to the newly
    promoted top mode when the durability floor allows; `follow_active` only
    realigns the active index when the order changes.
-   **`canary_interval_seconds`** — Seconds between optional canary probes;
    `0` disables (default).
-   **`canary_mode`** — Mode id probed by the canary hook; `-1` disables
    (default), valid `0..3`.

When active, the tracker exports `momo_replication_mode_score`,
`momo_replication_mode_samples`, `momo_replication_mode_latency_ns`,
`momo_replication_mode_throughput_bps`, `momo_replication_mode_success_rate`,
`momo_replication_mode_error_rate`, `momo_replication_mode_active`,
`momo_replication_mode_rank`, `momo_replication_mode_switches_total`, and
`momo_replication_order_changes_total`; these series are absent while ordering
is off.

### [daemon.N]

The configuration must contain a section for each daemon in the cluster, numbered sequentially starting from `0` (e.g., `[daemon.0]`, `[daemon.1]`). 

**Note:** In the **Balanced Primary** model, any node can act as the primary for a specific object based on its hash. The sequential IDs are used by the CRUSH algorithm to calculate placement.

-   **`host`**
    -   **Description:** The IP address and port for this specific daemon's main service.
    -   **Type:** String
    -   **Example:** `localhost:8080`

-   **`data`**
    -   **Description:** The path to the data storage directory for this daemon.
    -   **Type:** String
    -   **Example:** `/data/0`

-   **`drive`**
    -   **Description:** The device identifier for the drive where the data directory resides. This is used for accurate disk usage monitoring.
    -   **Type:** String
    -   **Example:** `/dev/sda1`

-   **`change_replication`**
    -   **Description:** The IP address and port where this daemon listens for commands to change its replication mode. This is used by the primary server's polymorphic engine to coordinate strategy changes across the cluster.
    -   **Type:** String (host:port)
    -   **Example:** `localhost:9090`

-   **`failure_domain`**
    -   **Description:** Optional failure-domain label (rack/zone/DC) for failure-domain-aware CRUSH placement (R1, #929). When at least one daemon declares a domain, replica placement maximizes the number of distinct failure domains per object; if `replication_factor` exceeds the number of distinct domains, placement still returns the full replica set and logs a degraded-mode warning. Empty means unclassified — all unclassified daemons share one default domain. When no daemon declares a domain, placement behaves exactly as before (flat WRH top-R).
    -   **Type:** String
    -   **Default:** (empty — unclassified)
    -   **Example:** `rack-a`, `dc=us-east1/rack=a`

-   **`weight`**
    -   **Description:** Placement weight for weighted rendezvous hashing (R11). A node with weight 3 receives roughly three times the share of a weight-1 node, so heterogeneous disks or hosts can be sized honestly.
    -   **Type:** Integer >= 1
    -   **Default:** `1`
    -   **Example:** `4`

-   **`drain`**
    -   **Description:** Removes the node from new placements while its existing blobs migrate to their placement holders through the bounded placement pass. Use `[rebalance] dry_run = true` first to size the move.
    -   **Type:** Boolean
    -   **Default:** `false`
    -   **Example:** `true`

-   **`oprf_share`**
    -   **Description:** The hex-encoded 256-bit Shamir share of the threshold OPRF secret assigned to this daemon (required when `oprf_enabled = true`). Each daemon holds a **distinct** share; no daemon holds the full secret, so no single server can evaluate the OPRF on a dedup tag alone. Shares are produced by a one-time dealer (see `crypto.GenerateOPRFShares`) and distributed out-of-band.
    -   **Type:** String (64 hex characters)
    -   **Example:** `c0ffee...` (64 hex chars)

-   **`oprf_share_index`**
    -   **Description:** The Shamir evaluation point of `oprf_share` (a daemon's index within the secret split). Must be unique across the cluster and within `[1, len(daemons)]`. Defaults to the daemon's 1-based position in the config when unset.
    -   **Type:** Integer
    -   **Default:** daemon position (1-based)

-   **`metrics_host`**
    -   **Description:** Optional per-daemon bind address for this node's `/metrics`/`/health` endpoint. Overrides `[metrics] prometheus_bind_host` for this node. Empty falls back to the global default (which itself defaults to all interfaces).
    -   **Type:** String (host/IP)
    -   **Default:** (empty — fall back to `[metrics] prometheus_bind_host`)
    -   **Example:** `127.0.0.1`

-   **`metrics_port`**
    -   **Description:** Optional per-daemon bind port for this node's `/metrics`/`/health` endpoint. Overrides `[metrics] prometheus_port` for this node. Must be in `[1, 65535]` when set. Use distinct ports per node in same-host/co-located topologies to avoid `EADDRINUSE`; empty falls back to the global `[metrics] prometheus_port`.
    -   **Type:** Integer (1-65535)
    -   **Default:** (empty — fall back to `[metrics] prometheus_port`, which defaults to disabled)

### [p2p]

This section controls the P2P gossip transport layer for decentralized cluster coordination. When enabled, nodes discover each other via gossip, exchange heartbeats with SWIM-style failure detection, and coordinate scatter-gather queries and lease-based consensus for deletes.

-   **`enabled`**
    -   **Description:** Enables or disables the P2P transport layer.
    -   **Type:** Boolean (`true` or `false`)
    -   **Default:** `false`

-   **`gossip_port`**
    -   **Description:** The port used for P2P gossip communication. This is separate from the main daemon port.
    -   **Type:** String
    -   **Default:** `4450`

-   **`write_timeout`**
    -   **Description:** Deadline for writing one P2P RPC frame to a peer, in seconds. Raise it for high-latency WAN links or very slow peers; lower it to fail writes faster.
    -   **Type:** Integer
    -   **Default:** `5`

-   **`read_timeout`**
    -   **Description:** Deadline for reading the next P2P RPC from a peer, in seconds. A silent peer trips it and is removed; lower it for faster dead-peer detection, raise it for slow or heavily loaded links.
    -   **Type:** Integer
    -   **Default:** `30`

-   **`gossip_interval`**
    -   **Description:** The interval in seconds between gossip rounds. Each round sends heartbeats to a random subset of peers.
    -   **Type:** Integer
    -   **Default:** `1`

-   **`suspicion_timeout`**
    -   **Description:** The timeout in seconds before a peer is marked as Suspect (unreachable). A peer is marked Offline after twice this timeout.
    -   **Type:** Integer
    -   **Default:** `5`

-   **`fanout`**
    -   **Description:** The number of peers to contact per gossip round for heartbeat exchange. When **0** (default), fanout is **adaptive** and scales with the number of alive peers as `ceil(ln N)`, bounded to `[1, 10]` — low on small clusters, higher on large clusters for faster convergence (issue #825). A positive value is an explicit fixed override.
    -   **Type:** Integer (`>= 0`; `0` = adaptive)
    -   **Default:** `0` (adaptive)

-   **`ping_timeout`**
    -   **Description:** The timeout in milliseconds for SWIM direct ping/ack probes.
    -   **Type:** Integer
    -   **Default:** `500`

-   **`indirect_ping_count`**
    -   **Description:** The number of peers to ask for indirect pings when a direct ping fails. Capped at 10.
Becomes a SWIM indirect ping fan-out.
    -   **Type:** Integer
    -   **Default:** `3`
    -   **Max:** `10`

-   **`scatter_gather_timeout`**
    -   **Description:** The timeout in seconds for scatter-gather query responses. Queries that don't respond within this window are skipped.
    -   **Type:** Integer
    -   **Default:** `5`

-   **`phi_accrual_mode`**
    -   **Description:** Optional phi-accrual failure detector input (adaptive models). `off` (default) preserves existing SWIM behavior with no tracker; `warn` observes contacts and records scores/crossings without changing peer state; `enforce` additionally marks an ALIVE peer SUSPECT when phi exceeds `phi_threshold`, with threshold/2 hysteresis to prevent oscillation. No wire changes; decisions are local.
    -   **Type:** String (`off`, `warn`, `enforce`)
    -   **Default:** `off`

-   **`phi_window_size`**
    -   **Description:** Bounded inter-arrival sample window per peer for phi accrual. Valid range `16`–`512`; invalid values fail load with `EINVAL`.
    -   **Type:** Integer
    -   **Default:** `100`

-   **`phi_min_samples`**
    -   **Description:** Minimum intervals before phi is scored. Valid range `2`–`64` and must not exceed `phi_window_size`.
    -   **Type:** Integer
    -   **Default:** `8`

-   **`phi_threshold`**
    -   **Description:** Phi suspicion threshold. Valid range `1`–`20`; `enforce` triggers suspicion above it and clears the per-peer latch below half of it.
    -   **Type:** Float
    -   **Default:** `8`

-   **`lease_timeout`**
    -   **Description:** The lease duration in seconds for lease-based consensus on S3 destructive operations (the delete lease consumes it since #1636). The native delete path keeps its caller-supplied operation timeout. Valid range `1`–`3600`; other values are a **load error** (`EINVAL`).
    -   **Type:** Integer
    -   **Default:** `10`

-   **`tls_cert_file`**
    -   **Description:** Path to a PEM-encoded TLS certificate for the node's P2P transport. When set together with `tls_key_file`, P2P traffic is encrypted with TLS. Must be set identically (or with certificates signed by a shared `tls_ca_file`) across all nodes for mutual authentication.
    -   **Type:** String (file path)
    -   **Default:** (none — P2P runs in plaintext with a CRITICAL warning)

-   **`tls_key_file`**
    -   **Description:** Path to the PEM-encoded private key that pairs with `tls_cert_file` for the node's P2P transport.
    -   **Type:** String (file path)
    -   **Default:** (none — P2P runs in plaintext with a CRITICAL warning)

-   **`tls_ca_file`**
    -   **Description:** Path to a PEM-encoded CA certificate used to verify peer certificates. Enables **mutual TLS (mTLS)**: when set, both the local node's certificate and each peer's certificate are validated against this CA (`RequireAndVerifyClientCert`), and peer verification is enforced. If omitted, TLS is still enabled (node presents its own certificate) but peer certificates are not verified against a CA.
    -   **Type:** String (file path)
    -   **Default:** (none — TLS without peer CA verification)

**TLS encryption note:** When `tls_cert_file` and `tls_key_file` are set, the P2P transport negotiates TLS with a minimum version of TLS 1.2. Peer ID authentication is always enforced via `AuthFunc` (a connecting peer's ID must fall within the configured daemon set), independent of TLS. If TLS files are not configured, the node logs a `CRITICAL` warning and falls back to plaintext — do not use in production.

### [storage]

This section controls the Content-Addressable Storage (CAS) engine, including backend selection, garbage collection, and tombstone retention.

-   **`backend`**
    -   **Description:** Selects the blob storage backend. The bbolt metadata database is always stored locally in `daemon.data`; only blob bytes are routed to the configured backend.
    -   **Type:** String
    -   **Default:** `local`
    -   **Valid values:**
        -   `local` — Local filesystem with tiered directory layout (default, backward-compatible)
        -   `nfs` — Local filesystem on an NFS mount (functionally identical to `local`; set `daemon.data` to the NFS mount path)
        -   `s3` — S3-compatible remote storage (requires `s3_*` config fields)
        -   `raw` — Raw block device (requires `raw_device_path` or `daemon.drive`)
        -   `volume` — Append-only volume superblocks for small blobs (see [Adaptive Volume Storage](#adaptive-volume-storage-r-vs-1128))
        -   `adaptive` — `volume` for blobs at or below `adaptive_threshold`, per-blob local files above it (see [Adaptive Volume Storage](#adaptive-volume-storage-r-vs-1128))

-   **`compression`**
    -   **Description:** Transparent at-rest blob compression codec. `gzip` compresses plaintext above the minimum size before encryption (compression wrapper is outermost: plaintext -> compress -> encrypt -> backend). Blobs without a valid header (legacy data) read unchanged; incompressible or tiny payloads store raw with a 16-byte header; content-addressing and verify-on-read stay on the plaintext SHA-256. S3/native range reads decompress from the start of the stream in v1 (documented cost).
    -   **Type:** String
    -   **Default:** `none`
    -   **Valid values:** `none`, `gzip`
-   **`compression_level`**
    -   **Description:** gzip compression level (1 fastest .. 9 smallest).
    -   **Type:** Integer
    -   **Default:** `5`
    -   **Valid range:** `1` to `9`
-   **`compression_min_size`**
    -   **Description:** Minimum plaintext size in bytes eligible for compression; smaller objects store raw with the 16-byte header.
    -   **Type:** Integer (bytes)
    -   **Default:** `1024`
    -   **Valid range:** `>= 1`

-   **`max_object_size`**
    -   **Description:** Object-size limit in bytes, enforced consistently by the server, S3 gateway, storage backends, and client pre-check. The S3 single-PUT and multipart-part ceilings stay at 5 GiB; a larger object requires multipart. Raising this only helps upgraded clients: older clients keep their historical 1 GiB pre-check. FUSE writes stream through a temporary spool and follow this same limit when mounted via `-imp fs`.
    -   **Type:** Integer (bytes)
    -   **Default:** `1073741824` (1 GiB)
    -   **Valid range:** `1` to `5497558138880` (5 TiB)
    -   **Per-surface effective maximum:**

        | Surface | Effective maximum | Notes |
        | --- | --- | --- |
        | Native TCP/QUIC upload | `max_object_size` | Streamed; server metadata check rejects above the limit. |
        | Server metadata/list validation | `max_object_size` | Peer lists are decoded against the same limit. |
        | S3 single PUT | `min(max_object_size, 5 GiB)` | Above the ceiling returns `EntityTooLarge`; use multipart. |
        | S3 multipart part | `min(max_object_size, 5 GiB)` | Oversized parts are refused, never truncated. |
        | S3 assembled object | `max_object_size` | Checked before hashing or storing. |
        | Raw / S3 blob store | `max_object_size` | Backend rejects above the limit; raw also guards its int64 offset. |
        | Volume backend | `min(max_object_size, 4 GiB - 1)` | Needle header length is a `uint32`; the 46-byte frame and 8-byte alignment mean the effective cap can be slightly lower. Larger blobs are refused with `ENOSPC`. |
        | Adaptive packaging | `max_object_size` | Blobs `<= adaptive_threshold` go to volume storage (same needle cap); larger blobs go to local files and use `max_object_size`. |
        | Client pre-check | `max_object_size` | Only for clients running this version; older clients still cap at 1 GiB. |
        | FUSE (`momofs`) | `max_object_size` | Streams through `<data>/fuse-spool`; bounded memory. Programmatic users keep the 1 GiB default unless they set `momofs.WithMaxObjectSize`. |

-   **`gc_interval`**
    -   **Description:** The interval in seconds between CAS garbage collection sweeps. The GC removes orphaned blobs (refcount=0) and expired tombstones.
    -   **Type:** Integer
    -   **Default:** `300` (5 minutes)

-   **`tombstone_retention`**
    -   **Description:** The duration in seconds to retain tombstones after deletion. Tombstones prevent resurrection of deleted objects and are cleaned up after this period.
    -   **Type:** Integer
    -   **Default:** `86400` (24 hours)

-   **`scrub_interval`**
    -   **Description:** The interval in seconds between background integrity scrub passes (issue #924). Each pass re-reads every referenced blob, re-derives its SHA-256, and quarantines any blob whose content no longer matches its content-address key so later reads fail explicitly with `ENOENT` instead of serving corrupt bytes.
    -   **Type:** Integer
    -   **Default:** `3600` (1 hour)

-   **`verify_on_read`**
    -   **Description:** When enabled, `CASStore.Get` re-derives the blob SHA-256 as the read stream ends and fails the read (integrity mismatch) if the bytes no longer match the content-address key, instead of serving corrupt data. Adds a full-hash cost per read; disable only when read throughput trumps integrity (not recommended) (issue #924).
    -   **Type:** Boolean
    -   **Default:** `true`

-   **`rebuild_interval`**
    -   **Description:** The interval in seconds between background self-heal rebuild passes (R2, #930). Each pass detects blobs below their target replica count and re-replicates them from a verified survivor (respecting R1 failure-domain placement), replacing any mark-and-hold quarantined copy. Active only when the daemon transport seam is wired (see `NewStoreWithRebuild`); single-node deployments are unaffected.
    -   **Type:** Integer
    -   **Default:** `300` (5 minutes)

-   **`degraded_read`**
    -   **Description:** Enables survivor-set read fallback (R2, #930): when a blob's local copy is missing or quarantine-marked, `Get` serves the first verified survivor replica (repair-on-read) instead of failing, and returns `ENOENT` only when no verified survivor exists. Active only when the daemon transport seam is wired.
    -   **Type:** Boolean
    -   **Default:** `true`

-   **`rebuild_workers`**
    -   **Description:** Bounds the number of concurrent blob repairs per rebuild pass (R2-C6, #930) to prevent a thundering herd on large clusters.
    -   **Type:** Integer
    -   **Default:** `4`

-   **`durability`**
    -   **Description:** The R3 write-durability barrier selected before a write is acknowledged (issue #931). `fsync` (default) fsyncs each blob's bytes before ack — the historical fully-durable behavior. `group-commit` covers a batch of renames with one winner-driven directory-fsync barrier and skips the per-blob data fsync (amortized cost; content addressing plus the R2 verified-read/self-heal loop covers any torn block between the barrier and OS writeback). `none` acknowledges buffered writes without any fsync — best-effort and explicitly **non-durable** (a crash may lose acknowledged writes). Applies to the local (and encrypted-local) backend; backends without fsync primitives rely on their own persistence guarantee.
    -   **Type:** String (`fsync` | `group-commit` | `none`)
    -   **Default:** `fsync` (empty config value also means `fsync`)
    -   **Invalid values:** rejected at config load (`EINVAL`)

-   **`s3_endpoint`**
    -   **Description:** S3-compatible API endpoint URL (e.g., `https://s3.amazonaws.com`). Only used when `backend = s3`.
    -   **Type:** String
    -   **Default:** (none)

-   **`s3_region`**
    -   **Description:** S3 region name. Only used when `backend = s3`.
    -   **Type:** String
    -   **Default:** (none)

-   **`s3_bucket`**
    -   **Description:** S3 bucket name for blob storage. Only used when `backend = s3`.
    -   **Type:** String
    -   **Default:** (none)

-   **`s3_access_key`**
    -   **Description:** S3 access key ID. Only used when `backend = s3`.
    -   **Type:** String
    -   **Default:** (none)

-   **`s3_secret_key`**
    -   **Description:** S3 secret access key. Only used when `backend = s3`.
    -   **Type:** String
    -   **Default:** (none)

-   **`s3_server_access_key`**
    -   **Description:** SigV4 access key ID accepted by this node's S3 gateway for inbound external clients (issue #656). When set, inbound SigV4 requests must present this access key and be signed with `s3_server_secret_key`, decoupling gateway credentials from the momo auth token. Must be configured together with `s3_server_secret_key`. When unset, the legacy single-token mode applies (access key and secret both derived from the global auth token).
    -   **Type:** String
    -   **Default:** (none)

-   **`s3_server_secret_key`**
    -   **Description:** SigV4 secret key used to verify inbound SigV4 signatures against this node's S3 gateway (issue #656). Only meaningful together with `s3_server_access_key`.
    -   **Type:** String
    -   **Default:** (none)

-   **`s3_path_style`**
    -   **Description:** Use path-style addressing (`endpoint/bucket/key`) instead of virtual-host style (`bucket.endpoint/key`). Required for MinIO and most S3-compatible APIs.
    -   **Type:** Boolean
    -   **Default:** `true`

-   **`s3_insecure`**
    -   **Description:** Allow an `http://` (cleartext) S3 endpoint. Defaults to `false`, in which case a non-`https://` endpoint is rejected at startup with an `EINVAL` config error so credentials and blob content are never sent in cleartext. When `true`, the endpoint may use `http://` and a prominent warning is logged at startup. `https://` endpoints are always accepted regardless of this flag.
    -   **Type:** Boolean
    -   **Default:** `false`

-   **`raw_device_path`**
    -   **Description:** Path to the raw block device for blob storage (e.g., `/dev/sda1`). Overrides `daemon.drive` if set. Only used when `backend = raw`.
    -   **Type:** String
    -   **Default:** (none; falls back to `daemon.drive`)


### `[recovery_qos]` — Unified Background I/O QoS (#1439)

Optional disabled-by-default shared scheduler for background scrub/rebuild (and future EC repair). Zero rates/concurrency mean unlimited, preserving historical behavior. `scrub_*` and `rebuild_*` token buckets are per-second; `max_concurrency` caps concurrent background slots; foreground latency/disk pressure pauses work with hysteresis (`pause_latency_ms` / `resume_latency_ms`, `disk_pause_percent`).

-   **`enabled`** — Boolean, default `false`.
-   **`scrub_bytes_per_sec`**, **`scrub_ops_per_sec`**, **`rebuild_bytes_per_sec`**, **`rebuild_ops_per_sec`**, **`rebalance_bytes_per_sec`**, **`rebalance_ops_per_sec`** — `>= 0`, default `0` (unlimited). Rebalance passes use the shared pause/rate budget while `[rebalance] max_bandwidth_mbps` remains the push limiter.
-   **`max_concurrency`** — `>= 0`, default `0` (unlimited).
-   **`pause_latency_ms` / `resume_latency_ms`** — `>= 0`, `resume <= pause`; default `0`.
-   **`disk_pause_percent`** — `0..100`, default `0` (disabled).

### `[consistency]` — Read Quorum Policy (#1443)

Optional read consistency policy applied to metadata resolution and blob reads. Default `any` preserves existing behavior/latency; `quorum` requires a strict majority of observed replicas; `all` requires every configured replica. Shortfall returns `EIO` (mapped by S3/native error layers). Metadata vector-clock ordering/repair and tombstone-safe resolution are unchanged.

-   **`read_quorum`** — Type: String. Default: `any`. Valid values: `any`, `quorum`, `all`.

### `[auto_drain]` — Hysteresis-Based Automatic Self-Drain (#1450)

Optional disabled-by-default apoptosis controller. When sustained bounded health degradation is detected, the node stops accepting new writes, keeps serving reads, marks itself drained in placement, migrates owned blobs under a timeout, and closes its listener on completion. Failed or timed-out migration aborts safely (clears draining, cooldown). Peers learn drain state via gossip.

-   **`enabled`** — Type: Boolean. Default: `false`.
-   **`interval_seconds`** — Sampling interval, must be `> 0`. Default: `5`.
-   **`disk_percent`** — Disk threshold, must be in `(0, 100]`. Default: `95`.
-   **`memory_percent`** — Memory threshold, must be in `(0, 100]`. Default: `90`.
-   **`goroutine_count`** — Goroutine threshold, must be `>= 1`. Default: `10000`.
-   **`read_latency_ms`** — Average request-latency threshold; `0` disables. Must be `>= 0`. Default: `0`.
-   **`sustain_samples`** — Consecutive unhealthy samples before trigger, must be `>= 1`. Default: `3`.
-   **`cooldown_seconds`** — Cooldown after aborted drain, must be `>= 0`. Default: `300`.
-   **`timeout_seconds`** — Bounded migration timeout, must be `> 0`. Default: `30`.

### `[cache]` — Cooperative Server Read Cache (#1466)

Optional disabled-by-default bounded in-memory read cache for verified blob bytes. Hits bypass local disk/redirect reads; entries are populated only on a clean full read whose bytes re-hash to the content hash, evicted deterministically (LRU) within `max_bytes`, and removed on expiry/quarantine/drop. A cache entry is never a replica and never appears in metadata/placement/scrub/GC/rebuild accounting.

-   **`enabled`** — Type: Boolean. Default: `false`.
-   **`max_bytes`** — Byte budget, must be `> 0`. Default: `8388608` (8 MiB).
-   **`ttl_seconds`** — Entry TTL, must be `>= 1`. Default: `60`.

### `[client_cache]` — Persistent Client Cache (#1466)

Optional disabled-by-default persistent client cache used by `client.Download`. Entries are keyed by tenant + wire name + content hash, written atomically, validated against the content hash, expire by mtime, and evict oldest entries within `max_bytes`. Corrupt/stale entries are removed and fall back to the server; OPRF mode disables the cache. Cache hits are local per-client identity and never bypass server auth/ACL on a miss.

-   **`enabled`** — Type: Boolean. Default: `false`.
-   **`dir`** — Cache directory; empty uses the OS user cache directory + `/momo`.
-   **`max_bytes`** — Byte budget, must be `> 0`. Default: `8388608` (8 MiB).
-   **`ttl_seconds`** — Entry TTL, must be `>= 1`. Default: `86400`.

### `[pins]` — GC Pin Auto-Policy (#1577)

Optional disabled-by-default policy that pins new writes whose namespace name starts with one of `auto_pin_prefixes`. Matching writes are pinned after success with identity `policy:auto-pin` and reason `auto-pin policy`; a pin failure never fails the write (it is audited). Pins protect blobs from GC and never bypass Object Lock. The S3 gateway exposes pin/unpin/inspect on `PUT/GET/DELETE /{bucket}/{key}?pin`; `momo_pins_active` and `/health/detailed` `pins` report the active pin count.

-   **`auto_pin_prefixes`** — Comma-separated namespace prefixes (`legal/, compliance/`); `*` matches every name; empty disables the policy. Invalid entries fail config load with `EINVAL`.
-   **`auto_pin_expiry_days`** — Pin lifetime in days; `0` means no expiry; valid `0`–`36500`; other values fail with `EINVAL`. Default: `0`.

### `[load_redirect]` — Load-Aware Read Redirection and Swarm Cohesion (#1451)

Optional disabled-by-default read redirection using gossip peer load. When enabled, a saturated node (or a node whose in-flight load exceeds the fresh peer median × `cohesion_ratio`) may stream a verified read from an alive, healthy, less-loaded placement replica; one hop only, per-peer cooldown, local fallback on failure. Read-only: no placement or durability change.

-   **`enabled`** — Type: Boolean. Default: `false`.
-   **`local_disk_saturated`** — Used-disk percentage threshold for local saturation. Must be in `(0, 100]`. Default: `95`.
-   **`local_inflight_saturated`** — In-flight requests threshold for local saturation. Must be `> 0`. Default: `1000`.
-   **`cooldown_seconds`** — Per-peer cooldown after a redirect selection; must be `>= 0`. Default: `5`.
-   **`cohesion_ratio`** — Swarm cohesion multiplier: redirect (when not saturated) if local in-flight is at least this × fresh peer median; `0` disables cohesion. Must be in `[0, 100]`. Default: `2.0`.
-   **`cohesion_min_peers`** — Minimum fresh alive peer reports required for cohesion. Must be `>= 1`. Default: `2`.
-   **Invalid values** — rejected at load with `EINVAL` naming the key.
-   **Telemetry** — `/health/detailed` `load_redirect` block (omitted without provider) and `momo_load_redirect_*` counters; redirects/failures are audit logged.

### `[rebalance]` — Stigmergic Load Balancing (R11, issue #1143)

Coordinator-free: every node evaluates its own disk pressure and acts locally.
A node above `disk_high_water` moves its coldest blobs (oldest write, as an
access-time proxy) to peers that already hold a replica of that blob, and drops
its local copy only after that peer acknowledges the bytes. Requires
`storage.degraded_read=true` — shedding leaves metadata in place, so reads fall
back to a verified survivor. Single-node deployments never shed.

-   **`enabled`** — Type: Boolean. Default: `false`.
-   **`interval`** — Evaluation period in seconds. Default: `60`.
-   **`disk_high_water`** — Used-disk percentage that starts shedding. Default: `85`.
-   **`disk_low_water`** — Used-disk percentage at which shedding stops. Must be below `disk_high_water`. Default: `70`.
-   **`max_shed_per_cycle`** — Upper bound on blobs moved per evaluation. Default: `64`.
-   **Preconditions:** `enabled=true` is rejected at load time unless `[p2p] enabled=true`, `storage.degraded_read=true`, `replication_factor >= 2`, and at least two daemons are configured — a shed blob must stay readable through a survivor, and a single node has nowhere to shed.
-   **`max_bandwidth_mbps`** — Cap on rebalance traffic in megabits per second, so shedding cannot starve foreground requests. `0` means unlimited; production deployments should set an explicit cap. Default: `0`.
-   **`peer_disk_saturated`** — Used-disk percentage at which a destination peer is treated as saturated and avoided when a healthier replica exists. Default: `95`.
-   **`peer_inflight_saturated`** — In-flight request count at which a destination peer is treated as saturated. Default: `1000`.
-   **`domain_probe_scan_cap`** — Maximum blobs one failure-domain pass probes. Raise on very large nodes; each probe is a network round trip. Default: `64`.
-   **`domain_probe_concurrency`** — In-flight presence probes per blob during a domain pass. Default: `8`.
-   **`domain_cycle_budget_seconds`** — Wall-clock budget for one failure-domain pass; expiry makes the pass stop without acting on an unknown live set. Default: `10`.
-   **`placement_scan_cap`** — Maximum blobs one weight/placement pass examines after a weight change or drain. Default: `64`.
-   **`dry_run`** — Logs the migrations a placement pass would perform without pushing or dropping bytes. Use it to size a weight change before applying it. Default: `false`.
-   **`access_heat_enabled`** — Arms the bounded in-memory access-heat sketch (#1442): `CASStore.Get` records reads in 4096 lock-free buckets (no allocation, ~32 KiB), halved each rebalance cycle, and shed/join ordering prefers least-accessed blobs with oldest-write fallback when disabled/unknown. Drops/GC clear buckets; telemetry via `/health/detailed` `access_heat` and `momo_access_heat_*`. Placement hint only, never durability. Default: `false` (historical oldest-write proxy).

### [coordination_failover] — Proactive Handoff (optional, #1148)

A node that is running out of resources resigns its coordination leases so a
healthy peer takes over, instead of failing mid-operation. Requires
`[p2p] enabled=true`. Thresholds are percentages of local capacity; `0` disables a
dimension. CPU and memory are read from `/proc` on Linux; other platforms report
them as unknown, so only the goroutine dimension fires there. Samples taken from a
very small process are ignored.

-   **`enabled`** — start the health monitor. Default: `false`.
-   **`interval`** — sampling period in seconds. Default: `10`.
-   **`cpu_threshold`** — resign when local CPU exceeds this percentage. Default: `90`.
-   **`memory_threshold`** — resign when used memory exceeds this percentage. Default: `90`.
-   **`goroutine_threshold`** — resign when the goroutine count exceeds this value. Default: `100000`.
-   **`cooldown`** — seconds to suppress repeat resignations while the node remains unhealthy. Default: `60`.

### [secrets] (optional, R9 #937)

This section controls external secret sourcing (R9, issue #937). When disabled (default), the application uses static configuration values directly from `momo.conf`. When enabled, secrets are resolved through a configurable chain of providers and versioned in a local BoltDB registry.

> **Rotation is not wired yet (#1329).** The registry records key versions, but no data path reads them: the daemon keeps using the secret resolved at startup. `Rotate` therefore refuses with `ENOTSUP` instead of reporting success, `rotation_interval` starts no scheduler, and `momo -imp rotate-secrets` reports the refusal. Reloading provider secrets (for example after a mounted secret file changes) still works: send `SIGHUP` or `POST /reload-secrets`, which re-reads the provider chain into the registry. A failed reload now answers `500`.

**Key Concepts:**

- **Provider Chain:** Secrets are resolved by trying each configured source in order until one returns a value. Default order: `env` (environment variables), then `file` (config file). Additional providers like Vault, AWS Secrets Manager, GCP Secret Manager, and Azure Key Vault are supported (Phase 2+).
- **Key Registry:** All keys are stored in a local BoltDB bucket (`key_registry`) with versioning, status tracking (`active`, `retired`, `compromised`, `pending_rotation`), and per-purpose isolation (`encryption`, `auth`, `e2ee`, `oprf`).
- **Rotation (refused):** `rotation_interval` and `momo -imp rotate-secrets` exist but report `ENOTSUP` while rotation is not connected to the data path (#1329). No key is generated, nothing is demoted, and the refusal is audited with `success=false`.
- **Reload:** `SIGHUP` or `POST /reload-secrets` re-reads the provider chain and records the current secret versions in the registry. This does not change the key in use.
- **Audit Trail:** Every rotation (success or failure) is logged to the `audit_log` BoltDB bucket with timestamp, purpose, old/new key IDs, operator, trigger type (`scheduled`/`manual`), success status, and error details.

**Configuration:**

-   **`enabled`**
    -   **Description:** Enables or disables the secrets management system. When `false` (default), the application uses static config values directly.
    -   **Type:** Boolean (`true` or `false`)
    -   **Default:** `false`

-   **`sources`**
    -   **Description:** Comma-separated ordered list of secret sources to try. The first source that returns a value wins. Supported sources: `env` (environment variables), `file` (config file), `vault` (HashiCorp Vault), `aws-sm` (AWS Secrets Manager), `gcp-sm` (GCP Secret Manager), `azure-kv` (Azure Key Vault).
    -   **Type:** Comma-separated list of strings
    -   **Default:** `env,file`

-   **`rotation_interval`**
    -   **Description:** Interval for automatic key rotation (Go duration string, e.g. `2160h` for 90 days). Empty disables it. Non-empty currently logs that rotation is not wired (#1329) and starts no scheduler.
    -   **Type:** Duration string
    -   **Default:** (empty — disabled)

-   **`rotation_grace_period`**
    -   **Description:** Grace window for retired keys once rotation is implemented. Accepted and validated, currently unused because rotation is refused (#1329). Default 24h.
    -   **Type:** Duration string
    -   **Default:** `24h`

-   **`env_prefix`** (deprecated, use `[secrets.env].prefix`)
    -   **Description:** Prefix for environment variables. Default `MOMO_`.
    -   **Type:** String
    -   **Default:** `MOMO_`

-   **`file_path`** (deprecated, use `[secrets.file].path`)
    -   **Description:** Path to the config file for the `file` provider.
    -   **Type:** String (file path)
    -   **Default:** `conf/momo.conf`

-   **`source_configs`** (mapping of source name to config, under `[secrets.<name>]`)
    -   **Description:** Per-source configuration. See below for each source.

    **`[secrets.env]`** (Environment Variables)
    -   **`prefix`**: Environment variable prefix (default: `MOMO_`). Secret name `encryption_key` becomes `MOMO_ENCRYPTION_KEY`.

    **`[secrets.file]`** (Config File)
    -   **`path`**: Path to the config file (default: `conf/momo.conf`).

    **`[secrets.vault]`** (HashiCorp Vault) — *Phase 2*
    -   `address`: Vault server address (e.g., `http://vault:8200`)
    -   `token`: Vault authentication token
    -   `path`: Secret path (e.g., `secret/data/momo`)
    -   `mount`: Vault mount path (default: `secret`)

    **`[secrets.aws-sm]`** (AWS Secrets Manager) — *Phase 2*
    -   `region`: AWS region (e.g., `us-east-1`)
    -   `secret_name`: Name of the secret in AWS Secrets Manager

    **`[secrets.gcp-sm]`** (GCP Secret Manager) — *Phase 2*
    -   `project_id`: GCP project ID
    -   `secret_id`: Secret ID in Secret Manager
    -   `version`: Secret version (optional, default: `latest`)

    **`[secrets.azure-kv]`** (Azure Key Vault) — *Phase 2*
    -   `vault_url`: Key Vault URL (e.g., `https://myvault.vault.azure.net/`)
    -   `secret_name`: Secret name
    -   `version`: Secret version (optional)

**Example:**

```ini
[secrets]
enabled = true
sources = env, file
rotation_interval = 2160h
rotation_grace_period = 24h

[secrets.env]
prefix = MOMO_

[secrets.file]
path = conf/momo.conf

# Phase 2 providers (not yet implemented):
# [secrets.vault]
# address = http://vault:8200
# token = your-vault-token
# path = secret/data/momo
# mount = secret

# [secrets.aws-sm]
# region = us-east-1
# secret_name = momo/encryption-key

# [secrets.gcp-sm]
# project_id = my-project
# secret_id = momo/encryption-key

# [secrets.azure-kv]
# vault_url = https://myvault.vault.azure.net/
# secret_name = encryption-key
```

### [momofs] (optional)

This section controls the momofs FUSE filesystem. It is entirely optional; the
FUSE transport itself is selected at launch with `-imp fs`.

-   **`consistency`**
    -   **Description:** **Deprecated.** The only accepted value is `cached`. The kernel provides native consistency (DAX/VirtioFS), so this option is redundant and is ignored with an `AUDIT` log entry. Any other value is rejected with an `EINVAL` config error.
    -   **Type:** String
    -   **Default:** (none)

-   **`enabled`**
    -   **Description:** Enables the distributed metadata catalog (R6 v2, #1142). When `true`, PUTs quorum-acknowledge across `metadata_replication` nodes, deletes propagate tombstones to the replica set, and a local miss is resolved from the replicas (vector-clock ordered, with read repair). Requires `[p2p] enabled=true`. When `false` (default) every node keeps its metadata local — single-node behaviour is unchanged.
    -   **Type:** Boolean
    -   **Default:** `false`

-   **`metadata_replication`**
    -   **Description:** Number of nodes that hold each metadata shard (M). Must be ≥ 1 and ≤ the daemon count.
    -   **Type:** Integer
    -   **Default:** `3`

-   **`metadata_quorum`**
    -   **Description:** Acknowledgements required for a metadata write **and delete** (W). Must be in `[1, metadata_replication]`; `0` means a strict majority (`M/2 + 1`). Values above the replica count are clamped to it so a misconfiguration cannot make every metadata write fail. Honoured since #1323 — before that the quorum was hardcoded.
    -   **Type:** Integer
    -   **Default:** `0` (majority)

-   **`metadata_ttl`**
    -   **Description:** Lifetime of the local metadata cache. **Not implemented** — no such cache exists, so setting this key is a **load error** (#1323).
    -   **Type:** Duration
    -   **Default:** `60s`

-   **`metadata_hint_replay_seconds`**
    -   **Description:** How often pending metadata hints are swept for peers already `ALIVE` (the missed-transition fallback; immediate replay on the ALIVE transition is unchanged). Valid range `5`–`3600` seconds; values outside fail loading with `EINVAL`. Hint TTL (1 h) and per-peer cap (4096) are unchanged (#1446).
    -   **Type:** Integer
    -   **Default:** `300`

### [s3] (optional)

Gateway tuning for the S3-compatible surface (R10, #938). The section and every
key in it are optional.

| Key | Required | Description |
|-----|----------|-------------|
| `lifecycle_worker_interval` | no | Interval for the lifecycle background worker, e.g. `1h`. It applies the configured bucket lifecycle rules (expiration → delete or, on a versioned bucket, a delete marker; transition → storage class). `0` (default) disables the worker. |
| `notification_retry_max` | no | Maximum delivery attempts per webhook notification rule, with exponential backoff between attempts. Default `3`; must be ≥ 1. Network errors and 5xx responses are retried; a 4xx is returned immediately. |
| `read_header_timeout` | no | Maximum seconds to read an S3 HTTP request or response header (default `10`, valid range `1`–`60`). Applies to `s3-tcp` and `s3-quic`; raise for slow external clients or high-latency links, but keep finite to bound slowloris exposure. |

## Example Configurations

### High-Durability Object Storage

```ini
[global]
debug = true
protocol = momo-quic
replication_factor = 5
replication_order = 3,2,1
polymorphic_system = true

[metrics]
interval = 10
min_threshold = 0.1
max_threshold = 0.9
fallback_interval = 30
prometheus_port = 9100

[daemon.0]
host = 10.0.0.1:8080
change_replication = 10.0.0.1:9090
data = /mnt/data/0
drive = /dev/nvme0n1
# ... additional daemons up to N

[p2p]
enabled = true
gossip_port = 4450
gossip_interval = 1
suspicion_timeout = 5
fanout = 3
ping_timeout = 500
indirect_ping_count = 3
scatter_gather_timeout = 5
# Production deployments should enable TLS to encrypt P2P traffic (see note below)
# tls_cert_file = /etc/momo/p2p.crt
# tls_key_file = /etc/momo/p2p.key
# tls_ca_file = /etc/momo/p2p-ca.crt

[storage]
gc_interval = 300
tombstone_retention = 86400
scrub_interval = 3600
verify_on_read = true
```

### NFS Storage Backend

To store blobs on an NFS-mounted filesystem, set `backend = nfs` and point `data` to the NFS mount path. The bbolt metadata database is also stored locally on the NFS mount. Note: NFS provides close-to-open consistency, not coherent consistency — suitable for single-writer-per-object workloads.

```ini
[storage]
backend = nfs
gc_interval = 300
tombstone_retention = 86400

[daemon.0]
data = /mnt/nfs/momo/node0
# ...
```

### S3 Storage Backend

To store blobs in an S3-compatible bucket (AWS S3, MinIO, etc.):

```ini
[storage]
backend = s3
s3_endpoint = https://s3.us-east-1.amazonaws.com
s3_region = us-east-1
s3_bucket = momo-blobs
s3_access_key = AKIAIOSFODNN7EXAMPLE      # notsecret
s3_secret_key = wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY  # notsecret
s3_path_style = false
gc_interval = 300
tombstone_retention = 86400
```

### Raw Device Storage Backend

To store blobs directly on a raw block device (no filesystem overhead):

```ini
[storage]
backend = raw
raw_device_path = /dev/sda1
gc_interval = 300
tombstone_retention = 86400
```

### Encrypted QUIC Deployment

To run the cluster securely over UDP using auto-generated TLS 1.3 certificates, simply change the `protocol` field.

```ini
[global]
protocol = momo-quic
auth_token = YOUR_SECURE_64_BYTE_TOKEN_HERE
polymorphic_system = true
# ... (metrics and daemon blocks remain the same)
```

### S3 Compatibility Layer (TCP or QUIC)

To allow standard AWS SDKs (like `aws-cli` or `boto3`) to upload, list, download, and delete files directly into the Momo replication ring, use the `s3-*` protocols.

```ini
[global]
protocol = s3-tcp # Or use s3-quic for secure deployments
polymorphic_system = true
# ... (metrics and daemon blocks remain the same)
```

Now, standard S3 client tools can list, download, and delete files directly over Momo's S3 REST gateway.

#### Examples (using aws-cli):

- **List Objects (ListObjectsV2):**
  ```bash
  aws s3 ls s3://any-bucket-name/ --endpoint-url http://127.0.0.1:4440
  ```

- **Download Object (GetObject):**
  ```bash
  aws s3 cp s3://any-bucket-name/file.txt ./file.txt --endpoint-url http://127.0.0.1:4440
  ```

- **Delete Object (DeleteObject):**
  ```bash
  aws s3 rm s3://any-bucket-name/file.txt --endpoint-url http://127.0.0.1:4440
  ```

## Multi-Tenancy, Authorization & Audit (R8, #936)

### `[tenant.<id>]` sections

Declare each tenant in its own section. The section suffix is the tenant ID
and must match the `id` key. Tenants are addressed on the S3 gateway by their
`auth_token` (sent as `Authorization: Bearer <token>` or as the SigV4 access
key). A tenant token is a credential in its own right: it authenticates the
request and binds the tenant for ACL checks, quota accounting and audit
attribution. In SigV4 single-token mode the presented access key is also the
signing secret, and a credential longer than the token width is refused with
`403` rather than compared.

A tenant with no ACL entry on a bucket is denied: ACLs are default-deny, so a
newly declared tenant needs at least one `allow` before it can read or write. Per-tenant key material is derived from the root key with HKDF-SHA256
(`info = tenantID`), so no two tenants share a KEK.

```ini
[tenant.acme]
id=acme
master_key_id=root-1
auth_token=acme-secret-token
quota_bytes=10737418240    # 0 = unlimited
quota_objects=100000       # 0 = unlimited
enabled=true
```

| Key | Required | Description |
|-----|----------|-------------|
| `id` | yes | Tenant identifier; must equal the section suffix. |
| `master_key_id` | yes | Root key used to wrap this tenant's KEK. |
| `auth_token` | yes | Opaque token presented by the tenant; must be ≤ `AuthTokenLength` bytes. |
| `quota_bytes` | no | Byte quota (0 = unlimited). |
| `quota_objects` | no | Object-count quota (0 = unlimited). |
| `enabled` | no | Defaults to `true`. |

**Declared tenants are persisted at startup** (#1325). The daemon writes every
`[tenant.<id>]` section into the tenant store before it opens its listener, because
the S3 handshake resolves a token by looking it up there — without this step a
tenant declared in configuration could not authenticate at all. Seeding is
idempotent. Pruning is conservative: a tenant present in the store but absent from
configuration is deleted **only when the configuration still declares at least one
tenant**, so dropping the whole section never revokes everything by accident,
while removing one of several does revoke it on the next start.

### `[acl.<bucket>]` sections

Declare bucket permissions. Each key is a tenant ID (`*` matches every tenant),
each value a comma-separated permission list. A permission prefixed with `!` is
stored as an explicit **deny**, which wins over an `allow` for the same resource.

```ini
[acl.photos]
acme = read,write
beta = read,!delete
* = read
```

| Permission | Grants |
|------------|--------|
| `read` | GET, HEAD, LIST |
| `write` | PUT, POST, COPY, DELETE |
| `delete` | DELETE (explicit) |
| `admin` | bucket configuration, versioning, lifecycle; bypasses ACL checks |

ACLs are **default-deny**: a bucket with no section is refused for every tenant, so
declaring an ACL is what makes a tenant usable. The same startup bootstrap applies
every section to the store and prunes buckets that are no longer declared (again
only when at least one section exists). An unknown permission name, an invalid
bucket name, an empty tenant key or an empty permission list fails the load with
the offending entry named, so a typo cannot silently widen access. Object-level
ACLs are not declarable yet — only bucket ACLs are.

**Quotas are enforced** (#1315). A tenant is charged for each object it stores:
bytes and object count, recorded in a `tenant_usage` bucket and checked in the
same transaction that applies the change, so concurrent uploads at the boundary
cannot overshoot. The reservation happens *before* the payload is read, so an
over-quota write is refused without consuming disk; a write that fails afterwards
(hash or checksum mismatch) releases its reservation, and a delete charges the
object back. Overwrites pay only the size difference and never consume another
object.

Two properties worth knowing:

- accounting counts **logical objects per tenant**, not content-addressed blobs —
  two names that deduplicate to the same bytes still count as two objects;
- enforcement is an **S3-gateway boundary**. The native protocols carry no tenant
  identity, so their writes are neither charged nor refused (they are audited).

A refusal is `403 QuotaExceeded`. `0` on either quota means unlimited.

> **Remaining limit (honest):** the per-tenant KEK is not yet selected per request
> — the node-wide at-rest key is still used. Tracked in
> `openspec/changes/r8-multitenancy-authz/tasks.md`.

### Authorization

Bucket and object ACLs are stored in the `acl` BoltDB bucket (not config),
managed through the storage API (`PutBucketACL`, `PutObjectACL`). Evaluation
is default-deny: a request is allowed only if an `allow` entry matches the
tenant and permission, and explicit `deny` entries win. Admins (tenant ID
`admin`) bypass ACL checks. Permissions are `read`, `write`, `delete`, and
`admin`, checked against resources `bucket/<name>` and `object/<bucket>/<key>`.

Evaluation is per level, in order — **object ACL, then bucket ACL**:

- an explicit `deny` at a level refuses the request immediately (it does not
  fall through to the broader ACL);
- an `allow` at a level permits it;
- no match passes to the next level, and no match anywhere means denied.

Within one level, a `deny` beats an `allow`. Entries with an empty `tenant_id`
apply to every tenant.

### `[audit]` section

Every mutating and read operation on the S3 gateway and the native TCP/QUIC
protocols is appended to a tamper-evident audit log. **Refusals are audited too**
— an ACL denial records `Authorize/denied` and an over-quota write records
`PutObject/denied`, both attributed to the tenant — and each increments
`momo_authorization_denials_total` or `momo_tenant_quota_refusals_total`, so a
dashboard can tell "unused" from "denied".

Denial records are rate-limited because the client induces them: an identical
`(tenant, operation, resource)` denial is written at most once per minute, and at
most 50 denial records per second are written whatever the resource names. The
**counters stay exact** — the audit log is an attributed sample, so a flood costs
disk only in the sample, not per request. Successful operations are never
suppressed. Suppression is reported in the daemon log once per hundred entries. Entries are SHA-256
hash-chained in the `audit_log` BoltDB bucket; `VerifyAuditLog` walks the chain
to detect tampering.

```ini
[audit]
enabled=true
retention_days=365
```

| Key | Required | Description |
|-----|----------|-------------|
| `enabled` | no | Defaults to `false`. |
| `retention_days` | no | Must be ≥ 1 when set; defaults to `365`. |

Retention is enforced: at daemon startup and then twice per retention window
(half the window, clamped to [10 minutes, 24 hours]; the 365-day default keeps
the historical 24-hour sweep), entries older than `retention_days` are deleted
from the log. Because the log is
hash-chained, the hash of the last deleted entry is recorded as the new chain
anchor (`audit_meta` bucket), so `VerifyAuditLog` still validates everything that
survives. Pruning deliberately gives up tamper evidence for entries older than
the window — that is the trade-off of any retention policy.

Two counters expose the mechanism: `momo_audit_prune_runs_total` (passes
executed) and `momo_audit_pruned_entries_total` (entries removed).

## Adaptive Volume Storage (R-VS, #1128)

Two additional `[storage]` backends pack small objects into append-only
*volume superblocks* (a SeaweedFS-style needle layout), giving O(1)
single-seek reads, sparse hole-punching deletion, and instant crash recovery.

| Key | Required | Description |
|-----|----------|-------------|
| `backend` | no | `volume` packs **all** blobs into superblocks; `adaptive` routes blobs at or below `adaptive_threshold` to superblocks and larger ones to the per-blob local layout. |
| `multipart_upload_ttl` | Go duration | `24h` | How long an incomplete S3 multipart upload keeps its spooled parts before being discarded. `0` disables reaping (an abandoned upload then pins its parts until the daemon restarts). A live upload is never touched; spilled parts live under `<data>/multipart-spill` (private 0700, ownership-marked), and the sweep also removes directories left behind by a daemon that died mid-upload. The sweep runs at half the TTL, clamped to [1 minute, 10 minutes], so short TTLs are not held for the old fixed 10-minute cadence. |
| `adaptive_threshold` | no | Size boundary in bytes for the `adaptive` backend (default `1048576`, 1 MiB). |
| `volume_size` | no | Bytes at which a superblock is sealed and a new one starts (default `1073741824`, 1 GiB; max 32 GiB). One blob in a superblock is limited to 4 GiB - 1 byte (the needle length is a uint32), so larger blobs are refused with `ENOSPC` even when `volume_size` is bigger. |

Superblock files live under `<daemon data dir>/volumes/vol-NNNN.dat`; needle
locations are indexed in `<volumes dir>/needles.db` (a dedicated bbolt file,
so it never contends with the CAS metadata DB's exclusive lock). Every needle
carries a CRC32C frame checksum and the object's SHA-256, and both are
re-verified on read — a torn or tampered needle fails closed.

Deletion uses `fallocate(FALLOC_FL_PUNCH_HOLE | FALLOC_FL_KEEP_SIZE)` to return
space to the filesystem; on filesystems without hole-punch support the needle
is tombstoned instead. On startup the active volume is truncated to the last
committed offset, so a crash mid-write cannot leave a partial needle.


### Raw backend space reclamation (#1460)

The raw block backend persists a coalescing free-extent list alongside its
allocation table (`raw_alloc.db` `raw_free` bucket). Deleted blob extents are
reused by later writes (first fit) before advancing the high-water offset;
adjacent deleted extents merge. Data is written before the allocation commit in
one bbolt transaction, so restart recovery preserves live blobs and reusable
space. `SpaceUsage`/`/metrics` expose `momo_raw_{used,free,fragmented,capacity}_bytes`.
No config key is required; ENOSPC is returned when the device is full.


### Metadata shard splitting (#1452)

Optional `[momofs]` keys: `metadata_shard_split_threshold` (metadata object
count, default `0` disables), `metadata_shard_split_max` (shard cap, default
`0` -> 65536, `> 65536` invalid), `metadata_shard_split_dry_run` (bool,
default `false`), `metadata_shard_split_auto_complete` (bool, default
`false`; commits a verified migration on metadata writes). When triggered, the ring enters migrating state with doubled
pending shards; metadata reads/writes/deletes route to the union of old and new
replica sets until `CompleteSplit`; `AbortSplit` restores the old ring. Invalid
negative bounds fail load with `EINVAL`. Existing 256-shard behavior is
unchanged when disabled.


### Placement epoch (#1520)

`[global] placement_epoch` (uint64, default `0`) accompanies the placement
fingerprint in gossip advertisements (`fingerprint|epoch`). A differing
fingerprint or epoch logs audit and refuses new writes while reads remain
available; automatic peer config apply is intentionally out of scope.


### Opt-in CRUSH tree placement (#1454)

`[global] placement_crush_tree` (bool, default `false`) enables deterministic
domain-aware tree selection (one node per failure domain by hash score, then
score fill) and switches the placement fingerprint algorithm label to
`crush-tree-v1`. Flat `wrr-lite-v1` remains default unchanged.


### Inline small blobs (#1462)

`[storage] inline_max_size` (bytes, default `0` disabled, valid `0..65536`)
stores eligible tiny payloads inline in the metadata DB bucket `inline_blobs`
instead of the blob backend. Inline is disabled with an audit log when at-rest
encryption or gzip compression is enabled; invalid values fail with `EINVAL`.
Default `0` preserves existing behavior exactly.


### Scheduled metadata snapshots (#1457)

`[storage] metadata_snapshot_interval_seconds` (default `0` disabled) and
`metadata_snapshot_keep` (default `7`, must be >=1) schedule whole-store
metadata-only snapshots with retention pruning. Snapshots are verified before
restore; blobs are immutable and never copied/deleted. Invalid values fail with
`EINVAL`.


### Large-object striping (#1463)

`[storage] large_object_stripe_size` (bytes, default `0` disabled, valid `0` or
`>= 4096`, `EINVAL` otherwise) opts into striping objects larger than the
threshold into `hash.stripe.N` backend blobs with an `object_stripes` metadata
record; reads reassemble stripes. Default 0 preserves existing behavior.


### Scrub depth (#1440)

`[storage] scrub_depth` selects `deep` (default: content-hash verification) or
`shallow` (blob existence/open only). Invalid values fail with `EINVAL`.
Missing blobs are tolerated in both modes.


### Capability tier placement (#1453)

`[daemon.N] tier` accepts `hot`, `warm`, or `cold` (empty default). Opt-in
`[tiering] enabled = true` with `preferred_tier` restricts new placement to
nodes carrying that tier when any exist; otherwise it falls back to all
eligible nodes. Default disabled preserves behavior; tier tags are part of the
placement fingerprint.


### Geo stretch / multisite (design, #1455)

Design-only phase; no config keys are active yet. Planned modes and safety
rules are specified in `docs/DESIGN/GEO_STRETCH_MULTISITE.md`; single-region
default remains unchanged.


### Notification webhook SSRF guard (#1538)

S3 notification webhook targets are validated to `http`/`https` and blocked by
default when resolving to loopback, private, link-local, unspecified or
multicast IPs; redirects are rejected and the dialed IP is re-checked. Set
`[s3] notification_allow_private_endpoints = true` (default `false`) to
explicitly allow local/private webhook targets for operator testing.
