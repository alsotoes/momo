---
title: "Measuring Replication Order in the Right Units"
date: "2026-12-11T23:07:52Z"
draft: false
post_type: architecture
tags:
  - replication
  - correctness
  - adaptive
  - bolt
categories:
  - metrics
summary: "The dynamic replication-order tracker compiled and exported beautiful gauges, but its scoring math compared raw bytes instead of throughput, treated unmeasured latency as perfect, and discarded peer broadcast failures. Fixing the units and the observation path made the adaptive order trustworthy."
artifacts: [{type: spec, path: openspec/changes/replication-order-correctness-v1}, {type: adr, path: docs/adr/0129-replication-order-correctness-v1.md}, {type: issue, id: "1425"}]
related: ["075-dynamic-replication-order", "064-failing-over-coordination-in-seconds", "090-http-headers-and-quic-accepts-need-bounds", "092-an-older-write-should-not-win", "093-warn-before-you-rewire"]
difficulty: "intermediate"
pattern: "measure-the-right-unit"
teaches:
  - "Why an EWMA score is only as trustworthy as its units and observation source"
  - "How a constraint that hard-codes a mode list silently drops a durable mode"
  - "How to keep adaptive defaults off while making every knob explicit"
---

The dynamic replication-order feature had all the right shapes. It had an EWMA
tracker, four weights that summed to one, a stability window, Prometheus gauges,
and tests showing that a higher-scoring mode moved first. Then we re-read the
scoring code with fresh eyes and found that the number it trusted was not the
number it thought it was measuring.

## The Real Problem

A tracker is a small model of reality. If its inputs are wrong, the cluster
patiently learns the wrong lesson and moves replication modes on the strength of
it. The audit found five places where the model disagreed with the system:

- `applyConstraints` looked for `Chain` and `Splay` by name and forgot
  `PrimarySplay`. A score order like `[Chain, None, PrimarySplay]` left the
  no-durability mode ahead of a replicated one. The slice-removal code could also
  shift the index of the replicated mode it was trying to protect.
- `pushNewReplicationMode` logged peer dial, deadline, and write errors and
  returned nothing. Every switch was observed as a success, so the error weight
  was dead and a half-failed broadcast looked perfect.
- Throughput updated from `float64(r.Bytes)` — raw bytes, not bytes per second.
  A slow 512 kB write could outrank a fast 64 kB write.
- Latency defaulted to a perfect score `1.0` before any sample arrived, and p99
  only ratcheted upward, so a single transient spike stayed in the score
  forever.
- Steady-state uploads were never observed at all. Only a controller switch
  produced a sample, so `min_samples = 30` could take hours and the data path
  could degrade without the tracker noticing.

There was a sixth, subtler bias that only showed up when we thought about the
data path. `PrimarySplay` sends three client connections in parallel; each
server sees one local disk write. `Chain` and `Splay` send one client
connection, and the primary waits for peer acknowledgements. Feeding both into
one latency EWMA would compare a one-hop local write against a three-hop
cluster operation and call one of them "faster".

## Why obvious solutions failed

The first thought was to make `latencyScore` default to `1.0` only for modes
that had never been tried, as if an unknown mode were a promising new option.
That still gives an untested mode the maximum latency component while a
measured mode has to earn it. It rewards ignorance. A configurable neutral
prior — default `0.5`, bounded to `[0,1]` — is honest: unknown is neither
perfect nor terrible, and experiments can choose a different midpoint.

The second shortcut was computing `bestLatencyNs` once and remembering it. That
works until the workload changes. Suppose a 4 KiB burst sets the best latency,
then traffic shifts to 512 KiB writes. Every mode's ratio to the old small
chunk minimum collapses toward zero, and the latency weight silently disappears.
The extrema must be recomputed from the currently tracked modes whenever scores
change.

The third shortcut was to add every upload observation from every node. That
looks complete, but the controller tracker lives on the lease holder, and uploads
hit any node. Without cross-node aggregation, non-controller nodes cannot update
the controller's tracker; without a source policy, switch broadcasts and
payload writes would also land in the same EWMA. Mixing a ~1 ms broadcast with a
~50 ms payload more than doubles the sample rate and blurs what latency means.

## The solution: one unit, one source, every limit explicit

The fixes are deliberately small and default-preserving:

```go
// Throughput is a rate, not a byte count. LatencyNs may be zero for a
// control-plane switch, where no payload bytes are transferred.
rate := float64(r.Bytes)
if r.LatencyNs > 0 {
	rate = float64(r.Bytes) / (float64(r.LatencyNs) / 1e9)
}
s.Throughput = ewma(s.Throughput, rate, t.alpha)
```

P99 keeps an EWMA too, using the same `alpha` as the mean, so a spike decays as
lower samples arrive instead of latching forever. The best latency and
throughput are recomputed from `t.stats` on every recompute, so a workload shift
moves the reference. Constraint handling is now a stable partition:

```go
// Every mode other than ReplicationNone is durable, including PrimarySplay.
// Partition instead of tracking indices that shift when None is removed.
func applyConstraints(order []int) []int {
	out := make([]int, 0, len(order))
	none := make([]int, 0, 1)
	for _, m := range order {
		if m == common.ReplicationNone {
			none = append(none, m)
			continue
		}
		out = append(out, m)
	}
	return append(out, none...)
}
```

Broadcast now returns `(succeeded, failed int)`. `switchTo` records a failure
when any peer write fails, including a partial failure. The tracker gets an
explicit `[replication_order] observation_source`:

- `control_plane` is the default when enabled. It preserves the previous
  broadcast-only behavior and keeps `enabled=false` byte-for-byte unchanged.
- `data_path` additionally records completed controller-local `Chain` and
  `Splay` uploads through an injected observer on `daemonRuntime`. Each
  observation carries mode, success, latency, and payload bytes. `PrimarySplay`
  and `ReplicationNone` are excluded from this comparable latency signal until
  trusted end-to-end feedback exists (#1474), and cross-node aggregation stays
  in #1475.

External S3 clients that need a server-side mode now consult the active dynamic
order and fall back to the static order when the feature is disabled or no
tracker is published. The neutral latency prior is exposed as
`unmeasured_latency_prior` (default `0.5`, validated to `[0,1]`); invalid
values fail configuration loading with `EINVAL`.

> **Pattern: Measure in the unit you rank on**
> Store rates as rates, make unknown values a configurable neutral prior, and
> recompute normalization extrema from current data instead of freezing a
> historical minimum.
> **Applies when**: an EWMA or scoring loop compares heterogeneous observations
> (control metadata vs payload latency, small vs large writes, mixed-hop modes).
> **Doesn't apply**: a single homogeneous metric where the unit never changes —
> adding a prior or dynamic extrema there is complexity without a signal.

## Verification

- Permutation tests cover every order of `None`, `Chain`, `Splay`, and
  `PrimarySplay`; `None` is always last and the relative order of durable modes
  is preserved.
- Broadcast tests prove all-success, total-failure, and partial-failure counts,
  and that a partial switch records a failure and non-zero error rate.
- Tracker tests prove bytes/second throughput, the default and configured
  neutral prior, decaying p99, and dynamic latency/throughput extrema after a
  workload shift.
- Server tests prove controller-local data-path observation for `Chain`/`Splay`,
  policy exclusion for `control_plane`/disabled, mode exclusion for
  `PrimarySplay`/`None`, non-controller exclusion, and dynamic vs static
  downgrade.
- Config tests cover defaults, overrides, and invalid values. The full suite,
  race tests on the touched packages, vet, gofmt, and lint pass.

## Failure modes and boundaries

- Data-path observation is controller-local in this change. Uploads handled by
  another node are not observed; this is documented and tracked by #1475.
- `PrimarySplay` and `ReplicationNone` do not feed the data-path latency signal.
  Comparisons stay apples-to-apples for server-coordinated modes; trusted
  `PrimarySplay` end-to-end feedback is #1474.
- With `enabled=false`, no tracker is created and uploads do nothing; the
  static operation sequence is unchanged. Changing config still requires a
  restart.
- The p99 estimate remains an approximation based on the EWMA mean; it is a
  ranking signal, not an SLO histogram.

## When NOT to use this pattern

Do not add observation sources, neutral priors, or dynamic extrema to a metric
that is already homogeneous and directly measured. If latency always means the
same end-to-end operation, the simpler EWMA is easier to reason about. Also do
not feed a policy-limited signal into a score and call it universal: if the
data path is only observed on one node, say so in the config docs and keep the
follow-up issue visible.

## References / Dig deeper

- Spec: `openspec/changes/replication-order-correctness-v1/`
- ADR: `docs/adr/0129-replication-order-correctness-v1.md`
- Issue: [#1425](https://github.com/alsotoes/momo/issues/1425)
- Follow-ups: [#1473](https://github.com/alsotoes/momo/issues/1473) (`finalTs`
  overwrite ordering), [#1474](https://github.com/alsotoes/momo/issues/1474)
  (trusted `PrimarySplay` feedback, shadow mode, guardrails, telemetry),
  [#1475](https://github.com/alsotoes/momo/issues/1475) (SWIM-gossip
  observation, exploration, contextual sizing)
- Standards: [docs/CORE/STANDARDS.md](../../CORE/STANDARDS.md)
- Related posts: `docs/blog/posts/075-dynamic-replication-order.md`,
  `docs/blog/posts/064-failing-over-coordination-in-seconds.md`
