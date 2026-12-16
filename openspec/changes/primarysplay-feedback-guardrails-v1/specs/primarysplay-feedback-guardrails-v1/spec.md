# Trusted PrimarySplay Feedback, Warn Mode, and Guardrails

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1474

Close the PrimarySplay observability gap and make self-tuning replication order
safe to roll out with explicit configurable guardrails.

## ADDED Requirements

### Requirement: Trusted PrimarySplay End-to-End Feedback

Authenticated native momo clients SHALL report PrimarySplay end-to-end upload
outcome (mode, success, latency, bytes, replicas, acked replicas) after a
PrimarySplay upload. The controller SHALL record it under `data_path`
observation only; S3/external clients SHALL NOT be able to inject feedback.

#### Scenario: Native PrimarySplay upload reports feedback
**Given** `replication_order` is active with `observation_source=data_path`
**When** a native client completes a PrimarySplay upload
**Then** the controller receives mode/success/latency/bytes/replicas/acked and
records one tracker observation

#### Scenario: Partial failure is reported as failure
**Given** a PrimarySplay upload reaches 2 of 3 replicas
**When** the client reports feedback
**Then** success is false, acked is 2, replicas is 3, and the tracker records a
failure sample

#### Scenario: External client cannot inject feedback
**Given** an external S3 client or a context where no trusted sink is attached
**When** it attempts feedback
**Then** no tracker observation is recorded and the request is refused

### Requirement: Rollout Modes

`[replication_order] mode` SHALL accept `off`, `warn` (`observe_only`), and
`auto`; legacy `enabled=true` SHALL map to `auto` when `mode` is absent.
`warn` SHALL compute/publish rankings and log proposals while keeping the live
switch order unchanged.

#### Scenario: Legacy focused config
**Given** `[replication_order] enabled = true` with no `mode`
**When** config loads
**Then** effective mode is `auto`

#### Scenario: Warn mode keeps live order
**Given** `mode = warn`
**When** the tracker produces a different order
**Then** gauges show the proposed ranking but the controller keeps the static
order

#### Scenario: Invalid mode
**Given** `mode = aggressive`
**When** config loads
**Then** loading fails with `EINVAL`

### Requirement: Reorder Guardrails

`min_score_delta` SHALL require the challenger score to exceed the incumbent by
at least the margin before reordering. `max_order_changes` per
`order_change_window_seconds` SHALL bound accepted order changes. Both SHALL be
configurable with conservative defaults and `0` SHALL disable the respective
guardrail.

#### Scenario: Sub-margin change is ignored
**Given** `min_score_delta = 0.1` and the challenger is only 0.05 better
**When** the reorderer recomputes
**Then** the existing order is retained

#### Scenario: Circuit breaker
**Given** `max_order_changes = 1` and window 60 s
**When** a second order change is proposed inside the window
**Then** the existing order is retained

### Requirement: Configurable Observation Sampling

`sample_every_n` SHALL default to `1` and accept positive integers; values >1
SHALL record only every Nth data-path observation.

#### Scenario: Sampling window
**Given** `sample_every_n = 2`
**When** three data-path observations are attempted
**Then** only the first and third are recorded

### Requirement: Prometheus Observability

With ordering active, the exporter SHALL emit active mode/rank, switch and
reorder counters, and per-mode latency/throughput/error/success gauges.

#### Scenario: Component gauges
**Given** a mode with samples
**When** `/metrics` is scraped
**Then** score, samples, latency, throughput, success rate, error rate, rank,
and counters are present or zero-valued as appropriate
