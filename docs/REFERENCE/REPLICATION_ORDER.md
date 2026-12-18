# Dynamic Replication Order (Adaptive Stigmergy)

> **TL;DR** — `[replication_order]` lets the metrics controller learn which
> replication modes are fastest and most reliable and reorder the mode sequence.
> It is **off by default** (`enabled=false`); the static `[global]
> replication_order` is then used verbatim. All learning, gossip, decay, size
> buckets and persistence are explicit opt-in keys.

## Quick start

```ini
[global]
replication_order = 3,2,1
polymorphic_system = true

[metrics]
interval = 10
min_threshold = 0.2
max_threshold = 0.8
fallback_interval = 60

[replication_order]
enabled = true
mode = auto                # off | warn | auto (default off)
observation_source = data_path
node_local_observation = true
gossip_aggregation = true
```

Start with `mode = warn` to observe proposed order changes in logs and metrics
without mutating the live mode. The full accepted key list and validation rules
live in [CONFIGURATION](../GUIDES/CONFIGURATION.md#replication_order-optional-1146).

## What each layer does

| Layer | Keys | Default | Effect |
|---|---|---|---|
| Rollout | `mode`, `enabled`, `reevaluate_seconds`, `min_samples`, weights | off, 600s | Compute scores from EWMA success/latency/throughput/error and propose an order. |
| Guardrails | `min_score_delta`, `max_order_changes`, `order_change_window_seconds` | 0.05, 3/3600s | Hysteresis and change breaker prevent thrash. |
| Observation | `observation_source`, `sample_every_n`, `unmeasured_latency_prior` | control_plane, 1, 0.5 | `data_path` adds completed Chain/Splay uploads and trusted native PrimarySplay feedback. |
| Live switch | `promotion_policy` | `promote_top` | Reorder reacts to active mode: promote new top when durability allows, or only realign (`follow_active`). |
| Decentralized | `node_local_observation`, `gossip_aggregation` | false | Every node records local samples and publishes a bounded digest in SWIM `MsgLoad`; controller merges per-peer **deltas** once per snapshot. |
| Non-stationary | `score_decay_seconds`, `score_decay_factor`, `canary_interval_seconds`, `canary_mode` | 0/0.1/-1 | Decay only idle modes; optional canary switch probes a demoted mode (off by default). |
| Contextual | `size_buckets` | empty | `OrderForSize(meta.Size)` routes primary server-coordinated Chain/Splay uploads by payload size; requires a Chain/Splay mode in `replication_order` (orders without one are rejected at load). |
| Persistence | `persist_interval_seconds` | 0 | Saves/restores stats in `<data_dir>/replication_order.db` (`replication_mode_perf`). |

## Boundaries and caveats

- **Default preserved.** With `enabled=false` (or `mode=off`), no learning,
  gossip digest, decay or contextual routing exists. Legacy `enabled=true`
  without `mode` maps to `auto`.
- **Non-controller feedback drop.** The native client sends PrimarySplay
  feedback to its initial target daemon only. A non-controller records it
  locally only when `node_local_observation=true` (then the SWIM digest carries
  it to the controller). With `node_local_observation=false`, valid feedback
  arriving at a non-controller is ignored without error. Use
  `node_local_observation=true` + `gossip_aggregation=true` in deployments that
  elect controllers away from the client target.
- **PrimarySplay size buckets.** Client-driven PrimarySplay negotiates its mode
  before payload size is known, so `size_buckets` do not change it; only
  primary server-coordinated Chain/Splay uploads are routed by size. A
  PrimarySplay-only (or None-only) `replication_order` with `size_buckets` is
  rejected at config load with `EINVAL`; mixed orders stay valid and emit one
  `AUDIT:` log line per daemon when a PrimarySplay upload ignores buckets
  ([#1482](https://github.com/alsotoes/momo/issues/1482)).
- **Peer hops.** Peer-forwarded uploads keep the primary's negotiated mode and
  do not record data-path observations; contextual routing and observations
  happen once, at the primary (#1483).
- **Decay is idle-only.** Active modes are not decayed; a stale or unselected
  mode loses confidence until fresh samples arrive or the optional canary
  probes it.
- **Gossip is advisory and bounded.** Digests carry at most 8 entries and a
  fixed-size encoding; unchanged snapshots add zero, sample counter resets are
  treated as a new snapshot.
- **Durability and security never adapt.** `ReplicationNone` stays last after
  replicated modes, `minimum_durability_factor` gates promotions, and external
  S3 clients cannot inject feedback.

## Verification surface

- Logs: `ADAPTIVE-ORDER` warnings/proposals (warn mode), restore/persist errors,
  canary probes in auto mode.
- Metrics: `momo_replication_mode_score`, `_samples`, `_latency_ns`,
  `_throughput_bps`, `_success_rate`, `_error_rate`, `_active`, `_rank`,
  `_switches_total`, `momo_replication_order_changes_total`.
- Restart/persistence check: `replication_order.db` restores stats when
  `persist_interval_seconds > 0`.

## Go deeper

| Topic | Document |
|---|---|
| Polymorphic controller and decision flow | [POLYMORPHIC_SYSTEM](POLYMORPHIC_SYSTEM.md) |
| Every key, default, validation error | [CONFIGURATION](../GUIDES/CONFIGURATION.md) |
| Replication modes and trade-offs | [REPLICATION_STRATEGIES](REPLICATION_STRATEGIES.md) |
| SWIM `MsgLoad` digest wire format | [P2P](P2P.md#load-summary-r11) |
| Native `ModeReplicationFeedback` control request | [PROTOCOL](PROTOCOL.md#trusted-upload-feedback-modereplicationfeedback) |
| Architecture summary and gauges | [ARCHITECTURE](../ARCHITECTURE.md) |
| Implementation inventory | [ADAPTIVE_GAPS](ADAPTIVE_GAPS.md) |
| Design decisions | [ADR 0141](../adr/0141-primarysplay-feedback-guardrails-v1.md), [ADR 0142](../adr/0142-swim-stigmergy-replication-order-v1.md), [ADR 0143](../adr/0143-replication-order-runtime-fixes-v1.md), [ADR 0144](../adr/0144-peer-hop-observation-fixes-v1.md) |
| OpenSpec changes | `openspec/changes/primarysplay-feedback-guardrails-v1/`, `swim-stigmergy-replication-order-v1/`, `replication-order-runtime-fixes-v1/`, `peer-hop-observation-fixes-v1/` |
| Engineering journal | Blog posts 091, 093, 094, 095, 096 under `docs/blog/posts/` |
