---
title: "Connection Capacity From Buffers, With the Basis in Plain Sight"
date: "2026-12-15T05:09:44Z"
draft: false
post_type: architecture
tags:
  - server
  - admission
  - observability
  - metrics
  - capacity
categories:
  - metrics
summary: "Admission capacity was sized from a hardcoded 4 MiB per-connection estimate with no visible basis. An opt-in derived model computes the estimate from the actual bounded buffers and exposes capacity, ceilings, clamps, and the binding constraint in health and metrics while keeping the historical default."
artifacts: [{type: spec, path: openspec/changes/connection-capacity-model-v1}, {type: adr, path: docs/adr/0147-connection-capacity-model-v1.md}, {type: issue, id: "1448"}]
related: ["026-metrics-observability", "099-when-the-clock-says-tomorrow", "102-gossip-tunables-without-restart", "112-lease-timeout-tells-the-truth"]
difficulty: "intermediate"
pattern: "probe-basis-visible"
teaches:
  - "Why a conservative hardcoded memory estimate hides operational truth"
  - "How to add an opt-in derived model without changing the historical default"
  - "How to expose which ceiling actually bound a capacity calculation"
---

A node with plenty of RAM and a high file-descriptor limit accepted
frustratingly few concurrent connections. The admission controller had chosen
a capacity between 32 and 10,000, and the daemon logged the final number once at
startup. It did not log whether the file descriptor limit or the RAM ceiling
had produced it, what per-connection memory estimate it used, or what the
clamps were. To answer "why is this limit what it is?", an operator had to read
the source.

That is the problem behind adaptive gap 2.4. The controller was protecting the
host from connection-driven memory exhaustion, which is the right job. But it
was doing so with a single hardcoded coefficient and no explanation.

## The Real Problem

The accept loop asks an admission controller for a slot before spawning a
connection goroutine. The controller is sized at startup from two host limits:

- the open-file-descriptor ceiling divided by four (a connection needs more
  than one descriptor when forwarding), and
- available RAM (cgroup limit or runtime fallback) divided by an estimated
  bytes-per-connection figure.

The smaller of those two is clamped to `[32, 10000]`. Memory and CPU pressure
then shed slots homeostatically: above 80% utilisation the limit drops to 50%
of capacity, above 90% to 25%.

The bytes-per-connection figure was a constant: 4 MiB. It was deliberately
conservative, but conservative has two costs. On a memory-rich node it
under-provisions capacity (4 MiB per connection is far more than the actual
bounded request and stream buffers), and on a buffer-heavy or different
protocol mix it may not reflect what the code really holds. Just as bad,
nothing exposed whether FD, RAM, or the upper clamp actually decided the final
number.

One more semantic trap: `[server] max_concurrent_connections` looks like an
admission limit, but it is the propagation/replication bound. Operators had to
know which of two similar numbers governed which path.

## Why the Obvious Solutions Failed

**Replace 4 MiB unconditionally with a buffer-derived estimate.** That would
silently change admission capacity on every upgrade. A smaller estimate raises
capacity, so existing deployments would start accepting more concurrent
connections without the operator asking for it — exactly what "never silently
raise safety clamps without measurement" warns against.

**Derive from `max_object_size`.** Tempting because object size is already
configurable, but bodies stream to disk spool; object size is not how much RAM
one connection holds. Using it would mis-size admission completely.

**Add a live recalibration loop with hysteresis.** Eventually useful, but the
estimate inputs here are static buffer bounds and host memory limits, not noisy
workload telemetry. Adding a goroutine and locking state before there is a
measurement model would add complexity without evidence. A startup probe with
an explicit, observable basis is the smallest honest step.

## The Solution

The change separates the capacity calculation from the controller, makes the
model selectable, and publishes the basis.

### 1. Pick the model in configuration, default to the old one

`[server] connection_capacity_model` accepts `fixed` (default) or `derived`.
An absent or empty key resolves to `fixed`; any other value fails configuration
load with `EINVAL` naming the key. In `fixed` mode the estimator uses the
historical `EstimatedPerConnRAMBytes = 4 MiB` and returns exactly the same
capacity as before for the same FD and RAM inputs.

`derived` mode sums the actual bounded buffer allowances in the request path:

```go
const (
    derivedS3RequestHeadBytes   = 64 << 10  // LimitedConnReader head bound
    derivedStreamingChunkBytes  = 64 << 10  // throttled streaming chunk
    derivedNetworkBufferBytes   = 128 << 10 // network/bufio allowance
    derivedGoroutineStackBytes  = 32 << 10  // goroutine stack allowance
    derivedPerConnOverheadBytes = 128 << 10 // metadata/JSON overhead
    derivedSafetyFactor         = 4
)
// Sum = 416 KiB * 4 = 1664 KiB, clamped to [512 KiB, 16 MiB].
```

The FD ceiling (`fdLimit / 4`, floored at 32) and RAM ceiling
(`usableRAM / estimate`, floored at 32) are combined as `min` and clamped to
`[32, 10000]` exactly as before. The RAM probe still reads cgroup v2/v1 limits
and falls back to runtime memory, then 4 GiB. No goroutines are added.

### 2. Return a snapshot, not just an integer

`sizeConnectionCapacity` is a pure function over measured host inputs and the
replication limit. It returns `ConnectionCapacityInfo`:

```go
type ConnectionCapacityInfo struct {
    Model                    string `json:"model"`
    Capacity                 int    `json:"capacity"`
    CurrentLimit             int    `json:"current_limit"`
    Active                   int    `json:"active"`
    EstimatedPerConnRAMBytes int64  `json:"estimated_per_conn_ram_bytes"`
    UsableRAMBytes           int64  `json:"usable_ram_bytes"`
    FDCeiling                int    `json:"fd_ceiling"`
    RAMCeiling               int    `json:"ram_ceiling"`
    MinClamp                 int    `json:"min_clamp"`
    MaxClamp                 int    `json:"max_clamp"`
    BindingConstraint        string `json:"binding_constraint"`
    ReplicationLimit         int    `json:"replication_limit"`
}
```

`BindingConstraint` is one of `fd`, `ram`, `max_clamp`, or `min_clamp` — the
answer to "why this number?". `ReplicationLimit` carries
`max_concurrent_connections` (default 1000) so the two bounds are visibly
distinct. The live controller implements `CapacitySnapshot()` reading its
capacity, current limit, and active counters from atomics, so health scrapes
never take the admission path lock.

### 3. Publish the basis where operators look

After the daemon constructs the controller it installs a provider on the
metrics collector. `/health/detailed` gains a `connection_capacity` object
when the provider is present (omitted for embedded/test collectors). `/metrics`
emits four label-free gauges:

- `momo_connection_capacity`
- `momo_connection_current_limit`
- `momo_connection_active`
- `momo_connection_estimated_ram_bytes`

Without a provider all four render as zero so dashboards stay valid. A
panicking provider is recovered and logged, never allowed to take down the
metrics endpoint.

## The Principle

> **Make the Probe Basis Visible**
> When a safety mechanism computes a limit from host limits and a constant
> estimate, return the whole basis (inputs, ceilings, clamps, binding
> constraint, estimate) rather than only the final number, and let the
> estimate come from named coefficients that map to the code's real buffers.
> Change the historical default only behind an explicit model switch, and never
> widen a safety clamp without measurement.
>
> **Applies when**: operators must explain or tune a computed limit; the
> inputs are measurable host constraints; a conservative default already
> exists.
> **Doesn't apply**: when the limit is a fixed product requirement with no
> meaningful "why", or when exposing the basis would leak sensitive host
> topology on an unauthenticated endpoint.

## How We Verified

- Configuration tests cover the absent default (`fixed`), the `derived` value,
  and refusal of an unknown value with `EINVAL` naming the key.
- The fixed-mode test reproduces the historical formula for FD 4096 / 8 GiB
  (FD ceiling 1024, RAM ceiling 2048, capacity 1024, binding `fd`), plus the
  upper clamp case (`max_clamp`) and lower-bound case (`min_clamp`).
- Derived-mode tests assert the exact coefficient sum (1664 KiB), bounds, a
  higher RAM ceiling than fixed for default buffers, FD-bound and RAM-bound
  cases, and the upper clamp when both ceilings are huge.
- The snapshot test acquires a slot and asserts `active=1` and live
  `current_limit`, then applies homeostatic shedding and checks the snapshot
  follows it.
- Metrics tests assert populated gauges and zero fallback; health tests assert
  the JSON block fields and omission without a provider.
- Existing concurrency/homeostasis tests run unchanged, plus the race suite and
  the linter.

## What Could Go Wrong (Failure Modes)

- **Derived underestimates real memory.** The coefficient sum is a model with
  a 4× safety factor, not a measurement of Go allocator overhead. Operators
  opt in and can inspect `estimated_per_conn_ram_bytes`; if real traffic shows
  pressure, switch back to `fixed` or adjust the coefficients in a follow-up.
- **Host memory probe is unrepresentative.** In unusual containers the cgroup
  file may be absent; the runtime fallback (`MemStats.Sys × 4`) and final
  4 GiB assumption can over- or under-state usable RAM. The basis exposes
  `usable_ram_bytes` so the mistake is visible.
- **Binding constraint is computed from pre-clamp raw ceilings.** That is
  intentional: when both raw ceilings exceed 10,000 the answer is
  `max_clamp`, not the larger of two irrelevant numbers.
- **`replication_limit` can be confused with admission capacity.** They are
  reported side by side and documented as different bounds, but the config
  key name `max_concurrent_connections` remains historical and could still
  mislead. Renaming it would be a breaking config change, out of scope.

## When NOT to Use This

Do not expose full host basis telemetry on an unauthenticated endpoint: the
detailed health handler is admin-token-protected or loopback-only by default,
while `/metrics` stays label-free and carries no host paths or addresses. Do
not add an opt-in derived model when the "estimate" would be another arbitrary
constant — derive it from named bounds that correspond to real allocations, or
keep the fixed model and expose only the ceilings.

## References / Dig deeper

- Specification: `openspec/changes/connection-capacity-model-v1/`
- Architecture decision: `docs/adr/0147-connection-capacity-model-v1.md`
- Sibling posts: [Metrics and Observability](/blog/posts/026-metrics-observability/), [When the Clock Says Tomorrow](/blog/posts/099-when-the-clock-says-tomorrow/)
- Adaptive gap 2.4: `docs/REFERENCE/ADAPTIVE_GAPS.md`
- Architecture and configuration: `docs/ARCHITECTURE.md` (homeostatic admission), `docs/GUIDES/CONFIGURATION.md` (`[server]`), `conf/momo.conf`
- Standards: [docs/CORE/STANDARDS.md](../CORE/STANDARDS.md)
- Code: `src/server/concurrency.go`, `src/server/metrics_exporter.go`, `src/server/daemon_runtime.go`, `src/common/config.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1448
