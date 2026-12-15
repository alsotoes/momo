# Phi-Accrual Failure Detection for SWIM/Health

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1459

Improve failure suspicion accuracy under variable network latency without breaking SWIM compatibility.

## ADDED Requirements

### Requirement: Phi Score Computation

The failure detector SHALL compute a bounded phi suspicion score from recent heartbeat/ack inter-arrival samples using a documented window and minimum sample threshold.

#### Scenario: Steady peer
**Given** a peer sends regular heartbeats within normal jitter
**When** samples accumulate above the minimum
**Then** its phi score remains below the suspicion threshold

#### Scenario: Silent peer
**Given** a peer stops responding beyond the configured threshold
**When** the scoring window elapses
**Then** its phi score rises above the suspicion threshold and the existing SWIM suspect path is eligible

### Requirement: Hysteresis and Bounded State

Suspicion transitions SHALL use hysteresis and bounded per-peer sample state so healthy jitter cannot flap peers or exhaust memory.

#### Scenario: Jitter spike does not flap
**Given** a single delayed heartbeat within the configured tolerance
**When** the score is evaluated
**Then** no persistent suspicion transition occurs

#### Scenario: Bounded samples
**Given** thousands of heartbeats from a peer
**When** samples are recorded
**Then** memory per peer stays within a fixed bound

### Requirement: Compatible Rollout and Observability

The feature SHALL be bounded by explicit configuration/defaults, preserve existing SWIM wire behavior, and expose phi/threshold/decision telemetry.

#### Scenario: Disabled feature
**Given** phi detection is disabled
**When** peers exchange heartbeats
**Then** existing timeout-based behavior is unchanged

#### Scenario: Mixed cluster
**Given** nodes with and without phi support share a cluster
**When** suspicion is computed locally
**Then** wire messages remain compatible and no node is forced to enable the feature
