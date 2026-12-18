# Bounded Phi-Accrual Failure Detection

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1459

Add a bounded, default-safe phi-accrual failure detector as a documented
input to SWIM suspicion, with configuration bounds, hysteresis, evaluation
tests, and telemetry, without changing wire protocol or default behavior.

## ADDED Requirements

### Requirement: Phi configuration with bounded values

`[p2p]` SHALL accept `phi_accrual_mode` (`off` default, `warn`, `enforce`),
`phi_window_size` (16–512, default 100), `phi_min_samples` (2–64, default 8),
and `phi_threshold` (1–20, default 8). Invalid values SHALL fail configuration
load with an error wrapping `syscall.EINVAL` naming the key. `phi_min_samples`
SHALL NOT exceed `phi_window_size`. Absent keys SHALL resolve to defaults.

#### Scenario: Defaults resolve to off

**Given** a valid `[p2p]` section without phi keys
**When** configuration loads
**Then** mode is `off`, window is 100, min samples is 8, threshold is 8

#### Scenario: Valid warn/enforce modes are accepted

**Given** `phi_accrual_mode = warn` or `enforce`
**When** configuration loads
**Then** the configured mode is retained

#### Scenario: Invalid values are refused

**Given** an unknown mode, window outside 16–512, min samples outside 2–64 or
above the window, or threshold outside 1–20
**When** configuration loads
**Then** loading fails with `syscall.EINVAL` naming the key

### Requirement: Bounded phi tracker math

The tracker SHALL keep a fixed-size inter-arrival window per peer (max 256
tracked peers), compute normal mean/variance from observed contact intervals,
and return phi = `-log10(Q(x))` where `x = (elapsed - mean) / stddev`, clamped
to a finite maximum. Before `min_samples` intervals are observed it SHALL
return 0. `Observe(peer, now)` SHALL be safe for concurrent readers/writers and
SHALL not grow memory unboundedly.

#### Scenario: Insufficient samples return zero

**Given** a fresh tracker with min samples 8
**When** fewer than 8 intervals are observed for a peer
**Then** `Score` returns 0

#### Scenario: Delayed contact raises phi above threshold

**Given** a peer with periodic 100ms contacts recorded
**When** no contact arrives for substantially longer than the mean
**Then** `Score` increases above the configured threshold and stays finite

#### Scenario: Healthy periodic contacts stay below threshold

**Given** a peer with healthy periodic 100ms contacts and moderate jitter
**When** `Score` is evaluated at the next expected contact
**Then** phi remains below the configured threshold

#### Scenario: Bounds hold under load

**Given** more than 256 peers observed and a window of 16
**When** observes are recorded
**Then** tracked peers and samples per peer never exceed their fixed bounds

### Requirement: Phi mode integration

In `off` mode no phi tracker SHALL be created and SWIM behavior SHALL match
the pre-change implementation. In `warn` mode contacts SHALL feed the tracker
and crossings/scores SHALL be recorded without changing peer state. In
`enforce` mode, `checkSuspicion` SHALL keep the existing timeout path and
additionally mark an ALIVE peer SUSPECT when `phi > threshold`.

#### Scenario: Off mode does not track

**Given** a gossiper in `off` mode
**When** contacts and suspicion checks run
**Then** no phi scores are tracked and existing SWIM transitions are unchanged

#### Scenario: Warn mode observes without changing state

**Given** a gossiper in `warn` mode with a peer exceeding the phi threshold
**When** the suspicion pass runs
**Then** the peer state is not changed by phi
**And** the crossing counter increments

#### Scenario: Enforce triggers suspicion

**Given** a gossiper in `enforce` mode and an ALIVE peer whose phi exceeds the
threshold
**When** the suspicion pass runs
**Then** the peer is marked SUSPECT and the suspicion counter increments

### Requirement: Phi hysteresis latch

A per-peer latch SHALL prevent repeated phi-triggered suspicion until phi
drops below `threshold/2`, preventing oscillation after recovery.

#### Scenario: Latched peer is not immediately re-suspected

**Given** a peer was just phi-suspended and recovered to ALIVE while phi is
still above `threshold/2`
**When** the next suspicion pass runs
**Then** phi does not mark it SUSPECT again
**And** once phi drops below `threshold/2` a later crossing can trigger again

### Requirement: Phi telemetry

When phi is enabled (`warn`/`enforce`) the daemon SHALL install a phi telemetry
provider. `/health/detailed` SHALL include a `phi_failure_detector` object with
mode, window, min samples, threshold, per-peer scores (bounded), crossings, and
suspicions when a provider is installed, and omit it otherwise. `/metrics`
SHALL emit `momo_phi_score{peer="<id>"}` per tracked peer,
`momo_phi_threshold_crossings_total`, `momo_phi_suspicions_total`, and
`momo_phi_enabled` (0/empty when no provider).

#### Scenario: Detailed health includes phi block when enabled

**Given** a collector with a populated phi provider
**When** `/health/detailed` is requested
**Then** JSON contains `phi_failure_detector` with mode/config/scores/counters

#### Scenario: Detailed health omits block without provider

**Given** a collector without a phi provider
**When** `/health/detailed` is requested
**Then** JSON does not contain `phi_failure_detector`

#### Scenario: Metrics reflect scores and zero fallback

**Given** a provider reporting phi mode `enforce`, one peer score, and counters
**When** `/metrics` is scraped
**Then** `momo_phi_score{peer="2"}`, `momo_phi_threshold_crossings_total`,
`momo_phi_suspicions_total`, and `momo_phi_enabled 1` are present
**Given** no provider
**Then** the aggregate gauges/counters render as zero and no peer score is emitted

### Requirement: Protocol compatibility and evaluation evidence

No gossip/SWIM RPC payload, message type, or membership rule SHALL change.
`warn` mode SHALL be available to evaluate detection latency and false
positives against the existing timeout detector before enabling `enforce`;
mixed-version clusters SHALL remain compatible because decisions are local.

#### Scenario: Wire payloads unchanged

**Given** any transport protocol
**When** phi mode is enabled and suspicion runs
**Then** heartbeat/ping/ack/indirect payload encodings are unchanged

#### Scenario: Evaluation compares detection latency and false positives

**Given** deterministic synthetic healthy-jitter, latency, and loss scenarios
**When** the existing timeout detector and phi threshold are compared
**Then** tests assert finite detection latency for unhealthy peers and bounded
false positives for healthy peers
