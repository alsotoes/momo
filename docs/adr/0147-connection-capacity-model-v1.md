# 0147-connection-capacity-model-v1

## Status
Accepted

## Confidence
High

## Context
Admission capacity is sized from a hardcoded 4 MiB per-connection estimate
(`EstimatedPerConnRAMBytes`) against FD and cgroup/RAM ceilings. Operators
cannot see which ceiling bound the capacity, and the estimate does not reflect
the actual streaming/request buffer bounds in the code. Adaptive gap 2.4 asks
to derive the estimate from actual buffers, make the probe basis observable,
and keep historical defaults.

## Decision
- Configurable capacity model: `[server]` SHALL accept `connection_capacity_model` with values `fixed` (default) and `derived`. An absent key or empty value SHALL resolve to `fixed`. Any other value SHALL fail configuration load with an error wrapping `syscall.EINVAL` that names the key.
- Fixed mode preserves historical capacity: In `fixed` mode the estimator SHALL use the historical 4 MiB (`EstimatedPerConnRAMBytes`) per-connection estimate and compute `min(fdLimit/4, usableRAM/estimate)` clamped to `[MinConcurrentConnections, MaxConcurrentConnections]`, producing the same capacity as before this change for the same FD and RAM inputs.
- Derived mode computes buffer-based estimate: In `derived` mode the per-connection estimate SHALL be the sum of named buffer allowances (S3 head 64 KiB, stream chunk 64 KiB, network/bufio 128 KiB, stack 32 KiB, overhead 128 KiB) times safety factor 4, clamped to `[512 KiB, 16 MiB]`.
- Derived capacity combines measured ceilings and clamps: The FD ceiling (`fdLimit/4`, floored at 32) and RAM ceiling (`usableRAM/estimate`, floored at 32) SHALL be combined as `min` and clamped to `[MinConcurrentConnections, MaxConcurrentConnections]`. Capacity SHALL use measured available RAM (cgroup or runtime fallback), with an injectable probe for tests.
- Snapshot exposes basis and live admission state: `ConnectionCapacityInfo` SHALL include mode, capacity, current limit, active slots, estimated per-connection bytes, usable RAM bytes, FD ceiling, RAM ceiling, minimum and maximum clamps, binding constraint, and the replication-bound value (`max_concurrent_connections` with default 1000). The in-flight controller SHALL return a snapshot with live `current_limit` and `active` values.
- Telemetry surfaces capacity and basis: The daemon SHALL install a connection-capacity provider after creating the admission controller. `/health/detailed` SHALL include a `connection_capacity` object when a provider is installed and omit it otherwise. `/metrics` SHALL emit `momo_connection_capacity`, `momo_connection_current_limit`, `momo_connection_active`, and `momo_connection_estimated_ram_bytes` gauges, zero when no provider is installed, label-free, without hot-path locking.
- Protocol independence and no behavior change by default: Admission sizing SHALL apply to all accepted data-plane connections through the existing accept-loop seam; no wire or transport framing changes. `fixed` mode SHALL be the default and SHALL NOT add goroutines, locks on request paths, or change `max_concurrent_connections` replication semantics.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/101-connection-capacity-from-buffers.md

## References
- Issue: #1448
- PR: #1499
- Spec: `openspec/changes/connection-capacity-model-v1/`
- Blog: docs/blog/posts/101-connection-capacity-from-buffers.md

