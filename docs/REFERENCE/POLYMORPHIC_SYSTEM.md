# Momo's Dual-Dimensional Polymorphic System

The defining feature of Momo is its **Dual-Dimensional Polymorphic Architecture**, which enables the system to adapt dynamically to both local load conditions (Runtime Adaptation) and traffic origins (Chameleon Wire Routing) with **zero manual configuration changes and zero runtime impact**.

## Overview: The Two Polymorphic Dimensions

Momo operates with dual dimensions of polymorphism:

1. **Dimension 1: Dynamic Replication Polymorphism (Runtime Adaptation):** The system dynamically monitors local CPU and Memory metrics on the primary (controller) node and automatically swaps cluster replication strategies (Chain, Splay, Primary-Splay) on-the-fly to handle load surges without service disruption.
2. **Dimension 2: Wire Protocol Polymorphism (Chameleon Wire Routing):** The server listens on the exact same port (e.g., `4440`) over TCP or QUIC, and dynamically adapts its wire framing to act as a standard S3 REST gateway (for tools like `aws-cli`) or a transactional replication peer (for inter-node cluster sync) with zero configuration changes.

## How It Works (Dimension 1: Dynamic Replication)

Momo utilizes a decentralized polymorphic engine. The **metrics/polymorphic controller** runs on the **controller node** — the holder of the `coordination/metrics-controller` lease when `[coordination] enabled=true`, otherwise daemon 0 for backward compatibility (see `metrics.GetMetrics` and `metrics.IsControllerNode`). A controller goroutine is launched at process start on every node; only the holder acts, and a non-holder stands by without stopping its loop. This component is responsible for the following:

1.  **Monitoring System Metrics:** The controller periodically samples the local CPU and memory usage of the controller node. The sampling interval is configurable in `momo.conf`.

2.  **Evaluating Thresholds:** The collected metrics are compared against predefined thresholds:
    *   **`min_threshold`**: If both CPU and memory usage are below this threshold, it indicates a low system load.
    *   **`max_threshold`**: If either CPU or memory usage rises above this threshold, it indicates a high system load.

3.  **Triggering Strategy Changes:** When a threshold is breached, the node initiates a change in the cluster's replication strategy.

> **Adaptive thresholds (opt-in, #1145).** With `[adaptive] enabled=true` the
> controller does not use the configured `max_threshold` verbatim. It learns the
> node's utilisation baseline with an EWMA and raises the upper threshold to
> `max(configured, mean + 2σ + 5)`, clamped to 60–95%; the lower threshold tracks
> the quiet level within 20–60%, the pair always keeps a ≥10-point gap, and changes
> under 5 points are ignored so the loop cannot oscillate. The configured value is
> a floor — learning can relax the loop for a genuinely busy baseline, never make
> it more permissive than the operator asked. Learned values persist in
> `<data_dir>/adaptive.db` and are exported as `momo_adaptive_*` gauges. With
> adaptive disabled (default) the static behaviour described above is unchanged.

> **Dynamic replication order at a glance:** see
> [REPLICATION_ORDER](REPLICATION_ORDER.md) for the progressive overview,
> behavior table, caveats and deep links. With `enabled=false` (default) the
> static sequence is used verbatim.
>
> **Dynamic replication order** (#1146/#1474, `[replication_order] mode=warn|auto`)
> ranks the mode sequence by observed success rate, latency, throughput
> (bytes/second), and error rate, reshaping once per stability window (default
> 10 min). `warn`/`observe_only` computes and exports rankings without mutating
> the live switch order; legacy `enabled=true` maps to `auto`. Configurable
> `min_score_delta` hysteresis and `max_order_changes` per
> `order_change_window_seconds` bound reorders; `sample_every_n` bounds
> observation cost. Failed (including partial) broadcasts record failure, p99
> decays via EWMA with `alpha`, extrema recompute dynamically, and
> `ReplicationNone` stays last after every replicated mode. The durability floor
> still applies. With `observation_source = data_path` (opt-in; default
> `control_plane`), controller-local `Chain`/`Splay` uploads and trusted native
> `PrimarySplay` end-to-end feedback feed the tracker; external S3 clients cannot
> inject scores. With `node_local_observation=true` every node records local
> observations, `gossip_aggregation=true` carries a bounded per-mode digest in
> SWIM load reports and merges each peer's newest snapshot once,
> `score_decay_seconds` avoids stale-metric starvation, `size_buckets` provides
> contextual `OrderForSize` ranking, and `persist_interval_seconds` persists
> stats in BoltDB. Reorder changes follow the active mode: `promote_top`
> (default) switches to a promoted top mode when durability allows,
> `follow_active` only realigns; gossip merges per-peer deltas, decay is idle-only,
> an optional canary probe is off by default, and `size_buckets` route
> primary server-coordinated uploads (peer forwards keep their negotiated mode
> and do not record data-path samples). Non-controller nodes record local
> PrimarySplay feedback when `node_local_observation=true`; with
> `node_local_observation=false` that feedback is dropped on non-controllers by
> design (documented in the reference). Client-driven `PrimarySplay` negotiates
> mode before payload size is known, so size buckets do not affect it: a
> PrimarySplay-only or None-only `replication_order` with `size_buckets` is
> rejected at load (`EINVAL`), while mixed orders stay valid and log one audit
> warning when PrimarySplay ignores buckets (#1482). Disabled by default: the operator sequence is used
> verbatim, with only threshold crossings moving the index.
    *   **Under high load:** Switch to a *less* robust strategy (e.g., Splay -> Chain).
    *   **Under low load:** After a `fallback_interval`, switch to a *more* robust strategy (e.g., Chain -> Splay).

4.  **Cluster-Wide Broadcast:** When a node decides on a new replication strategy, it **broadcasts** this change to **all other daemons** in the cluster via their configured `change_replication` endpoint. This ensures that every potential "Primary" node (as determined by CRUSH) stays synchronized with the current cluster policy.

### Decision Flow Diagram

```
                      +-----------------------------+
                      | Metrics Component           |
                      | (controller node: lease    |
                      | holder, else daemon 0)      |
                      +-----------------------------+
                                     |
                                     v
+-------------------------------------------------------------------------+
|                   Is CPU or Memory usage > max_threshold?               |
+-------------------------------------------------------------------------+
          |                                                 |
        (Yes)                                             (No)
          |                                                 |
          v                                                 v
+-----------------------------+               +----------------------------------+
|      HIGH SYSTEM LOAD       |               |         NORMAL SYSTEM LOAD       |
+-----------------------------+               +----------------------------------+
          |                                                 |
          v                                                 | Is CPU and Memory usage < min_threshold
+-----------------------------+                             | AND has `fallback_interval` passed
| Switch to LESS robust       |                             | since the last HIGH load event?
| strategy AND broadcast to   |                             |
| all nodes in config.        |                             +---------------------------------+
+-----------------------------+                                       |                |
                                                                      (Yes)            (No)
                                                                      |                |
                                                                      v                v
                                                          +--------------------------+  (Do Nothing)
                                                          | Switch to MORE robust     |
                                                          | strategy AND broadcast to |
                                                          | all nodes in config.      |
                                                          +---------------------------+
```

## Example Scenario

Consider a `replication_order` of `3,2,1` which maps to `primary-splay, splay, chain`.

1.  The system starts in **primary-splay** mode (mode `3`).
2.  A large number of files are uploaded, causing CPU usage to exceed the `max_threshold`.
3.  The metrics component detects this and switches the strategy to **splay** (mode `2`), which is less demanding.
4.  If the load continues to increase and breaches the threshold again, the system will switch to **chain** (mode `1`).
5.  Once the file uploads are complete and the system load remains low (below `min_threshold`) for the duration of the `fallback_interval`, the metrics component will switch the strategy back to **splay** (mode `2`) and, if conditions remain calm, eventually back to **primary-splay** (mode `3`).

## Benefits of a Polymorphic System

This adaptive capability provides several key advantages:

*   **Optimal Performance:** By dynamically adjusting to the current workload, the system avoids being overwhelmed during periods of high traffic.
*   **Enhanced Data Redundancy:** During periods of low activity, the system can automatically switch to a more robust replication strategy, maximizing data safety without manual intervention.
*   **Resilience:** The system can gracefully handle sudden spikes in load without failing, simply by degrading its replication strategy temporarily.
*   **Efficiency:** Resources are used more effectively, as the system only employs resource-intensive strategies when it has the capacity to do so.

In essence, the polymorphic system allows Momo to strike a dynamic balance between performance and data redundancy, making it a powerful and intelligent replication solution.
