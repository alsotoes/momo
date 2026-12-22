---
github_issue_id: 1448
github_issue_url: https://github.com/alsotoes/momo/issues/1448
github_issue_title: "feat(server): derive connection-capacity model from actual buffering and expose telemetry"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium]
github_pr_id:
---
# Change: Connection-Capacity Model and Basis Telemetry

**PR:** https://github.com/alsotoes/momo/pull/1499

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1448 (tracking)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)

## Why

Admission capacity is sized from a hardcoded 4 MiB per-connection estimate
(`EstimatedPerConnRAMBytes`) against FD and cgroup/RAM ceilings. Operators
cannot see which ceiling bound the capacity, and the estimate does not reflect
the actual streaming/request buffer bounds in the code. Adaptive gap 2.4 asks
to derive the estimate from actual buffers, make the probe basis observable,
and keep historical defaults.

## What Changes

- `src/common/config.go` / `struct.go`: add `[server]
  connection_capacity_model` with values `fixed` (default, historical 4 MiB
  estimate unchanged) and `derived` (opt-in buffer-derived estimate). Any
  other value fails load with `EINVAL` naming the key. `max_concurrent_connections`
  keeps its replication-bound semantics.
- `src/server/concurrency.go`: factor capacity sizing into a pure
  `sizeConnectionCapacity` model returning a `ConnectionCapacityInfo` snapshot
  (mode, capacity, current limit, active, estimated per-connection bytes,
  usable RAM, FD ceiling, RAM ceiling, min/max clamps, binding constraint,
  replication limit). `derived` sums named buffer coefficients (S3 head 64 KiB,
  streaming chunk 64 KiB, network/bufio allowance 128 KiB, goroutine stack
  allowance 32 KiB, per-connection overhead 128 KiB) times safety factor 4,
  clamped to [512 KiB, 16 MiB], using the measured available RAM probe.
  `fixed` keeps the 4 MiB estimate and produces the identical capacity for the
  same FD/RAM inputs. Clamp `[32, 10000]` unchanged, no new goroutines or
  recalibration loop.
- `src/server/metrics_exporter.go` / `daemon_runtime.go`: install an optional
  connection-capacity provider after the controller is constructed; expose a
  `connection_capacity` block in `/health/detailed` and `momo_connection_capacity`,
  `momo_connection_current_limit`, `momo_connection_active`,
  `momo_connection_estimated_ram_bytes` gauges (zero without provider). Live
  current-limit and active values are read from the controller atomics at
  scrape time.
- Tests: config default/valid/invalid; fixed-mode capacity equality with
  historical formula; derived estimate component bounds and capacity outcomes
  via injectable RAM/FD probes; binding-constraint coverage (fd, ram, max/min
  clamps); telemetry populated/zero/omitted; live homeostatic limit visible;
  existing concurrency tests unchanged; `-race`.
- Docs: ADAPTIVE_GAPS 2.4 to implemented, ARCHITECTURE homeostatic admission,
  CONFIGURATION `[server]`, `conf/momo.conf`; ADR via `make adr-sync`; blog post
  101 with bidirectional related links and STANDARDS link.

## Non-Goals

- No runtime recalibration goroutine/hysteresis loop (startup probe + explicit
  basis telemetry only; no measurement model yet).
- No change to homeostatic CPU/memory thresholds or `max_concurrent_connections`
  semantics.
- No new wire/protocol fields.

## Impact

Default `fixed` behavior is unchanged (same 4 MiB estimate, same capacity for
the same host measurements). Operators opting into `derived` get a smaller,
buffer-derived estimate and can inspect capacity, ceilings, clamps, and binding
constraint in metrics and detailed health.
