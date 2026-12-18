# Connection-Capacity Model and Basis Telemetry

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1448

Make the admission connection-capacity estimate selectable between the
historical fixed value and an opt-in buffer-derived estimate, expose the probe
basis as telemetry, and keep `max_concurrent_connections` clearly separate
from admission capacity.

## ADDED Requirements

### Requirement: Configurable capacity model

`[server]` SHALL accept `connection_capacity_model` with values `fixed`
(default) and `derived`. An absent key or empty value SHALL resolve to `fixed`.
Any other value SHALL fail configuration load with an error wrapping
`syscall.EINVAL` that names the key.

#### Scenario: Absent key defaults to fixed

**Given** a valid `[server]` section without `connection_capacity_model`
**When** configuration loads
**Then** `ConnectionCapacityModel` is `fixed`

#### Scenario: Derived is accepted

**Given** `[server] connection_capacity_model = derived`
**When** configuration loads
**Then** `ConnectionCapacityModel` is `derived`

#### Scenario: Unknown value is refused

**Given** `[server] connection_capacity_model = auto`
**When** configuration loads
**Then** loading fails with `syscall.EINVAL` naming
`connection_capacity_model`

### Requirement: Fixed mode preserves historical capacity

In `fixed` mode the estimator SHALL use the historical 4 MiB
(`EstimatedPerConnRAMBytes`) per-connection estimate and compute
`min(fdLimit/4, usableRAM/estimate)` clamped to
`[MinConcurrentConnections, MaxConcurrentConnections]`, producing the same
capacity as before this change for the same FD and RAM inputs.

#### Scenario: Fixed mode matches the historical formula

**Given** FD limit 4096 and 8 GiB usable RAM
**When** capacity is sized in `fixed` mode
**Then** fd ceiling is 1024, ram ceiling is 2048, capacity is 1024
**And** the binding constraint is `fd`

#### Scenario: High-memory fixed ceiling clamps at 10000

**Given** very large FD limit and usable RAM
**When** capacity is sized in `fixed` mode
**Then** capacity is `MaxConcurrentConnections` (10000)
**And** the binding constraint is `max_clamp`

### Requirement: Derived mode computes buffer-based estimate

In `derived` mode the per-connection estimate SHALL be the sum of named buffer
allowances (S3 head 64 KiB, stream chunk 64 KiB, network/bufio 128 KiB, stack
32 KiB, overhead 128 KiB) times safety factor 4, clamped to
`[512 KiB, 16 MiB]`.

#### Scenario: Derived estimate uses named coefficients

**Given** default buffers
**When** the derived per-connection estimate is computed
**Then** it equals `(64+64+128+32+128) KiB * 4 = 1664 KiB`
**And** the value is within `[512 KiB, 16 MiB]`

### Requirement: Derived capacity combines measured ceilings and clamps

The FD ceiling (`fdLimit/4`, floored at 32) and RAM ceiling
(`usableRAM/estimate`, floored at 32) SHALL be combined as `min` and clamped to
`[MinConcurrentConnections, MaxConcurrentConnections]`. Capacity SHALL use
measured available RAM (cgroup or runtime fallback), with an injectable probe
for tests.

#### Scenario: Derived RAM ceiling is above legacy for default buffers

**Given** 8 GiB usable RAM and FD limit 65536
**When** capacity is sized in `derived` mode
**Then** the RAM ceiling uses the derived estimate and is larger than with the
fixed 4 MiB estimate
**And** the upper clamp remains 10000

#### Scenario: Binding constraint reports the limiting factor

**Given** FD ceiling below RAM ceiling and within clamps
**When** capacity is sized
**Then** binding constraint is `fd`
**Given** RAM ceiling below FD ceiling and within clamps
**Then** binding constraint is `ram`
**Given** both ceilings above 10000
**Then** binding constraint is `max_clamp`

### Requirement: Snapshot exposes basis and live admission state

`ConnectionCapacityInfo` SHALL include mode, capacity, current limit, active
slots, estimated per-connection bytes, usable RAM bytes, FD ceiling, RAM
ceiling, minimum and maximum clamps, binding constraint, and the
replication-bound value (`max_concurrent_connections` with default 1000). The
in-flight controller SHALL return a snapshot with live `current_limit` and
`active` values.

#### Scenario: Snapshot reports live values

**Given** a controller with capacity 100
**When** one slot is acquired and the snapshot is requested
**Then** active is 1 and current limit is 100
**And** after homeostatic shedding updates the limit the snapshot reflects it

### Requirement: Telemetry surfaces capacity and basis

The daemon SHALL install a connection-capacity provider after creating the
admission controller. `/health/detailed` SHALL include a `connection_capacity`
object when a provider is installed and omit it otherwise. `/metrics` SHALL
emit `momo_connection_capacity`, `momo_connection_current_limit`,
`momo_connection_active`, and `momo_connection_estimated_ram_bytes` gauges,
zero when no provider is installed, label-free, without hot-path locking.

#### Scenario: Detailed health includes capacity block

**Given** a metrics collector with a populated connection-capacity provider
**When** `/health/detailed` is requested
**Then** the JSON contains `connection_capacity` with capacity, current limit,
active, estimated bytes, ceilings, clamps, binding constraint, and
replication limit

#### Scenario: Detailed health omits block without provider

**Given** a metrics collector without the provider
**When** `/health/detailed` is requested
**Then** the JSON does not contain `connection_capacity`

#### Scenario: Metrics reflect provider and zero fallback

**Given** a provider reporting capacity 1024 and limit 512
**When** `/metrics` is scraped
**Then** the gauges show capacity 1024 and current limit 512
**Given** no provider
**Then** all four gauges are emitted as zero

### Requirement: Protocol independence and no behavior change by default

Admission sizing SHALL apply to all accepted data-plane connections through
the existing accept-loop seam; no wire or transport framing changes. `fixed`
mode SHALL be the default and SHALL NOT add goroutines, locks on request paths,
or change `max_concurrent_connections` replication semantics.

#### Scenario: Default unchanged

**Given** an absent capacity model key
**When** the daemon starts
**Then** capacity and homeostatic behavior match the pre-change fixed model
