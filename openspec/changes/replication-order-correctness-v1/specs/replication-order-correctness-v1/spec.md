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

Throughput SHALL be bytes per second, unmeasured latency SHALL use a neutral
prior rather than a perfect score, and p99 SHALL decay instead of only
ratcheting upward.

#### Scenario: Slow large sample
**Given** two samples with equal byte counts and different latencies
**When** scores are computed
**Then** the faster sample scores higher on throughput

#### Scenario: No latency sample yet
**Given** a mode with zero latency observations
**When** its latency score is computed
**Then** it does not receive the maximum latency score

#### Scenario: Transient spike
**Given** a latency spike followed by lower samples
**When** the p99 estimate updates
**Then** it decreases with the EWMA rather than staying at the spike forever

### Requirement: Steady-State Observation

Completed data-path uploads SHALL contribute observations with mode, success,
latency, and byte count, under an explicit source policy that prevents
double-counting with controller switch observations.

#### Scenario: Normal uploads accumulate samples
**Given** the feature is enabled and uploads succeed in the active mode
**When** the observation policy includes the data path
**Then** the mode's sample count grows without requiring a mode switch

#### Scenario: Disabled feature
**Given** `replication_order.enabled=false`
**When** uploads complete
**Then** no tracker observation is recorded and behavior is unchanged

### Requirement: Dynamic Downgrade Order

External-client mode downgrade SHALL consult the active dynamic order, falling
back to the static config order when the feature is disabled or unavailable.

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
