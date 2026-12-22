# 0141-primarysplay-feedback-guardrails-v1

## Status
Accepted

## Confidence
High

## Context
`Chain`/`Splay` uploads wait for peer ACKs, so server-side latency reflects
cluster durability. `PrimarySplay` fans out from the client, so servers only
see one-hop local disk latency and cannot compare modes fairly. Enabling
self-tuning order also has no safe rollout mode, hysteresis, circuit breaker,
or high-IOPS sampling control.

## Decision
- Trusted PrimarySplay End-to-End Feedback: Authenticated native momo clients SHALL report PrimarySplay end-to-end upload outcome (mode, success, latency, bytes, replicas, acked replicas) after a PrimarySplay upload. The controller SHALL record it under `data_path` observation only; S3/external clients SHALL NOT be able to inject feedback.
- Rollout Modes: `[replication_order] mode` SHALL accept `off`, `warn` (`observe_only`), and `auto`; legacy `enabled=true` SHALL map to `auto` when `mode` is absent. `warn` SHALL compute/publish rankings and log proposals while keeping the live switch order unchanged.
- Reorder Guardrails: `min_score_delta` SHALL require the challenger score to exceed the incumbent by at least the margin before reordering. `max_order_changes` per `order_change_window_seconds` SHALL bound accepted order changes. Both SHALL be configurable with conservative defaults and `0` SHALL disable the respective guardrail.
- Configurable Observation Sampling: `sample_every_n` SHALL default to `1` and accept positive integers; values >1 SHALL record only every Nth data-path observation.
- Prometheus Observability: With ordering active, the exporter SHALL emit active mode/rank, switch and reorder counters, and per-mode latency/throughput/error/success gauges.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/093-warn-before-you-rewire.md

## References
- Issue: #1474
- PR: #1478
- Spec: `openspec/changes/primarysplay-feedback-guardrails-v1/`
- Blog: docs/blog/posts/093-warn-before-you-rewire.md

