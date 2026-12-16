---
title: "Warn Before You Rewire: Trusted Feedback and Guardrails for Replication Order"
date: "2026-12-11T23:07:52Z"
draft: false
post_type: architecture
tags:
  - replication
  - adaptive
  - metrics
  - correctness
categories:
  - metrics
summary: "PrimarySplay had no fair end-to-end signal and self-tuning order had no safe rollout mode. Trusted native-client feedback, warn mode, hysteresis, a circuit breaker, sampling, and richer gauges make adaptive replication order operable."
artifacts: [{type: spec, path: openspec/changes/primarysplay-feedback-guardrails-v1}, {type: adr, path: docs/adr/0141-primarysplay-feedback-guardrails-v1.md}, {type: issue, id: "1474"}]
related: ["091-measuring-replication-order-in-the-right-units", "092-an-older-write-should-not-win", "094-let-every-node-teach-the-order", "095-when-the-order-changes-change-the-mode"]
difficulty: "intermediate"
pattern: "observe-before-act"
teaches:
  - "Why client-side replication needs trusted end-to-end feedback"
  - "How warn mode, hysteresis, and a circuit breaker make adaptive ordering safe"
  - "Why hot-path observation needs a configurable sampling knob"
---

Adaptive replication order had become honest about units, failures, and
extrema. Two problems remained before an operator would trust it in production.
`PrimarySplay` still had no comparable latency signal: the client fans out, so
each server only measures one local disk write. And turning the feature on had
no graduation path: it either stayed off or rewired the live order immediately.

## The Real Problem

A mode ranking is only fair if it compares the same job. `Chain` and `Splay`
wait for peer ACKs, so their server-side latency includes cluster durability.
`PrimarySplay` returns from each server after one local write while three
client connections run in parallel. Comparing those timings would make
`PrimarySplay` look artificially fast.

The client, however, already knows the truth: it starts the fan-out, waits for
all replicas, and knows how many ACKs arrived. It just had no way to tell the
controller. Letting an arbitrary client send a latency number would be worse
than having no signal, so the report must be authenticated and trusted.

The second problem is social more than technical. An operator should be able to
run the ranker, watch its proposals and gauges, and only later let it apply
changes. Without hysteresis, one noisy sample can swap modes; without a rate
limit, a flapping workload can rewrite the order repeatedly.

## Why obvious solutions failed

The first shortcut was to use the existing peer `HasBlob` or broadcast paths to
infer PrimarySplay success. They see one node at a time. The failure that
matters is cluster-wide: the client knows whether all replicas acknowledged.

The second shortcut was to measure latency in the server for PrimarySplay too.
That is the bias we were trying to remove; local disk time cannot represent the
durable fan-out.

The third shortcut was to expose only one boolean `enabled`. It cannot express
"compute and alert, do not apply". Replacing it outright would break existing
configs, so the new `mode = off | warn | auto` keeps legacy `enabled=true`
mapping to `auto` and accepts `observe_only` as an alias for `warn`.

## The solution: trusted feedback and explicit rollout controls

A new native control mode `ModeReplicationFeedback` (`'F'`) carries a small
validated JSON payload from an authenticated momo client to a daemon:

```go
type UploadFeedback struct {
	Mode      int   `json:"mode"`
	Success   bool  `json:"success"`
	LatencyNs int64 `json:"latency_ns"`
	Bytes     int64 `json:"bytes"`
	Replicas  int   `json:"replicas"`
	Acked     int   `json:"acked"`
}
```

The payload is accepted only for `PrimarySplay`, with positive latency,
non-negative bytes, at least one replica, and `Success == (Acked == Replicas)`.
The sink is attached only to native communicators that are not external
clients; S3 gateways never implement the setter, so an external client cannot
inject a score. On the controller, the feedback is recorded under the existing
`observation_source = data_path` policy, which also observes controller-local
`Chain`/`Splay` uploads. On every other node it is ignored.

Rollout and guardrails are explicit keys:

```ini
[replication_order]
mode = warn                 # off | warn | auto
min_score_delta = 0.05      # challenger must beat incumbent by this much
max_order_changes = 3       # per order_change_window_seconds
order_change_window_seconds = 3600
sample_every_n = 1          # record every Nth data-path observation
```

In `warn` mode the ranker still runs, reorders its proposed list, logs
proposals, and exports gauges; the controller keeps its live order. Hysteresis
replays the candidate order through adjacent overtakes, requiring enough
samples and a score margin before a challenger moves ahead. The circuit breaker
caps accepted changes per window. `sample_every_n` lets high-IOPS deployments
avoid taking the tracker lock on every finalize while leaving `1` available for
benchmarks.

Observability now covers the missing pieces: active mode, per-mode rank,
component gauges for latency, throughput, success rate, and error rate, plus
counters for mode switches and accepted order changes.

> **Pattern: Observe Before You Act**
> Roll out adaptive control through an observe-only mode, bound it with
> hysteresis and a rate limit, and collect a trusted end-to-end signal from the
> party that actually knows the outcome.
> **Applies when**: a controller wants to rewire a live path based on observed
> performance, especially when the observer and the affected operation are
> different components.
> **Doesn't apply**: deterministic policy with no feedback loop, or signals
> without an authenticated origin — an untrusted score is worse than no score.

## Verification

- Config tests cover default off, legacy `enabled=true` to auto, warn /
  observe_only / auto / off precedence, overrides, zero guardrails, and every
  invalid value with `EINVAL`.
- Reorderer tests cover hysteresis blocking a small gain then accepting a
  large one, and the circuit breaker blocking a second change inside the
  window without incrementing the counter.
- Transport tests cover feedback frame decoding, validation, sink refusal,
  status bytes, and a full net.Pipe handshake round trip; server tests cover
  controller-only recording, partial failure, policy refusal, sampling, and
  invalid feedback rejection. Client tests cover the report gate and best-effort
  fan-out.
- Metrics tests cover active/rank gauges, component gauges, and counters.
  The full suite, race checks, vet, gofmt, and lint pass.

## Failure modes and boundaries

- Feedback is best-effort: a failed report never changes the upload result. If
  no controller receives it, that mode simply has fewer samples.
- Trusted feedback is native-client only. S3/external clients still use the
  server-coordinated path and cannot change scores.
- Hysteresis and the circuit breaker delay adaptation by design; an operator
  who wants fast local experiments sets smaller values or `0` to disable them.
- Warn mode still lets normal threshold-driven mode switches run; it withholds
  only the dynamic reordering of the order list.
- Cross-node aggregation of observations remains #1475.

## When NOT to use this pattern

Do not add trusted feedback from clients you cannot authenticate, and do not
let a single observation jump the order in production without hysteresis. If
the workload is stable and modes are equivalent, the static order is simpler
and easier to reason about.

## References / Dig deeper

- Spec: `openspec/changes/primarysplay-feedback-guardrails-v1/`
- ADR: `docs/adr/0141-primarysplay-feedback-guardrails-v1.md`
- Issue: [#1474](https://github.com/alsotoes/momo/issues/1474)
- Related: [#1425](https://github.com/alsotoes/momo/issues/1425),
  [#1475](https://github.com/alsotoes/momo/issues/1475),
  [#1403](https://github.com/alsotoes/momo/issues/1403)
- Standards: [docs/CORE/STANDARDS.md](../../CORE/STANDARDS.md)
