# Replication-Order Correctness and Observation

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1425

Make the dynamic replication order's constraint, scoring, observation, and
downgrade paths correct and trustworthy when explicitly enabled, without
changing behavior when disabled.

## ADDED Requirements

### Requirement: All Replicated Modes Constrain None

The ordering constraint SHALL treat every mode other than `ReplicationNone` as
replicated, including `ReplicationPrimarySplay`.

#### Scenario: PrimarySplay after None
**Given** a tracker order evaluates to Chain, None, PrimarySplay
**When** constraints are applied
**Then** None moves after PrimarySplay and no durable mode is skipped

### Requirement: Broadcast Failures Are Observed

A mode switch SHALL record failure when peer mode propagation fails, and SHALL
distinguish full success from partial success.

#### Scenario: Peer rejects the new mode
**Given** a switch whose broadcast reaches some peers and fails on another
**When** the mode observation is recorded
**Then** the sample carries a failure (not a success) and the error signal is
non-zero

### Requirement: Scoring Uses Real Units

Throughput SHALL be bytes per second, unmeasured latency SHALL use a
configurable neutral prior (`[replication_order] unmeasured_latency_prior`,
default `0.5`, validated in `[0, 1]`) rather than a perfect score, p99 SHALL
decay via EWMA using the configured `alpha` instead of only ratcheting upward,
and the best latency and throughput extrema SHALL be recomputed dynamically
across tracked modes when scores are evaluated.

#### Scenario: Slow large sample
**Given** two samples with equal byte counts and different latencies
**When** scores are computed
**Then** the faster sample scores higher on throughput

#### Scenario: No latency sample yet
**Given** a mode with zero latency observations
**When** its latency score is computed
**Then** it receives the configured neutral prior rather than the maximum score

#### Scenario: Configured neutral prior
**Given** `unmeasured_latency_prior = 0.25` and a mode with zero latency samples
**When** its latency score is computed
**Then** the latency component equals `0.25`

#### Scenario: Transient spike
**Given** a latency spike followed by lower samples
**When** the p99 estimate updates
**Then** it decreases with the EWMA rather than staying at the spike forever

#### Scenario: Workload shift
**Given** the fastest mode later records higher latency
**When** scores are recomputed
**Then** the best-latency reference moves with the current tracked modes
instead of staying anchored to the old minimum

### Requirement: Steady-State Observation

Completed data-path uploads SHALL contribute observations with mode, success,
latency, and byte count only under `[replication_order] observation_source =
control_plane | data_path` (default `control_plane`; invalid values fail with
`EINVAL`). Data-path observation is controller-local and records only
`Chain`/`Splay` uploads on the controller node, excluding `PrimarySplay` and
`ReplicationNone`, with no double-counting.

#### Scenario: Normal uploads accumulate samples
**Given** the feature is enabled with `observation_source = data_path` and a
controller-local `Chain` or `Splay` upload succeeds
**When** the upload finalizes
**Then** the mode's sample count grows with success, latency, and byte count
without requiring a mode switch

#### Scenario: Control-plane default
**Given** the feature is enabled without an explicit `observation_source`
**When** uploads complete
**Then** only controller switch observations are recorded; data-path uploads
do not add samples

#### Scenario: PrimarySplay excluded
**Given** data-path observation is enabled
**When** a `PrimarySplay` or `ReplicationNone` upload finalizes
**Then** no data-path tracker observation is recorded

#### Scenario: Non-controller node
**Given** a node is not the controller lease holder
**When** a `Chain` or `Splay` upload finalizes
**Then** no data-path tracker observation is recorded

#### Scenario: Disabled feature
**Given** `replication_order.enabled=false`
**When** uploads complete
**Then** no tracker observation is recorded and behavior is unchanged

#### Scenario: Invalid observation source
**Given** `[replication_order] enabled=true` with an unknown `observation_source`
**When** configuration loads
**Then** loading fails with `EINVAL`

### Requirement: Dynamic Downgrade Order

External-client mode downgrade SHALL consult the active dynamic order, falling
back to the static config order when the feature is disabled or unavailable.
Cross-node order propagation remains deferred with #1475.

#### Scenario: Reordered modes
**Given** the active dynamic order differs from the configured order
**When** an external S3 client needs a server-side mode
**Then** the downgrade follows the active order

#### Scenario: Feature disabled
**Given** the dynamic feature is off
**When** downgrade runs
**Then** the static configured order is used

### Requirement: Compatibility

The change SHALL NOT enable the feature, alter default weights, or change
observable behavior when `enabled=false`.

#### Scenario: Existing deployment
**Given** no `[replication_order]` opt-in
**When** the daemon runs
**Then** mode switching and downgrade behave as before
