# Recovery QoS Follow-Up

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1513

Harden shared RecoveryQoS shutdown behavior and integrate rebalance into the
shared pause/rate budget without changing defaults.

## ADDED Requirements

### Requirement: Shutdown-cancelled background waits

Store close SHALL cancel scrub/rebuild QoS waits and concurrency acquires via a
close channel; cancellation SHALL stop background work cleanly without loading
errors and SHALL NOT block `CASStore.Close`.

#### Scenario: Close while paused

**Given** QoS is paused and scrub is running
**When** `Close` is called
**Then** Close returns promptly and the scrub pass stops cleanly

#### Scenario: Closed done channel

**Given** WaitDone/AcquireDone is called with a closed done channel
**When** it runs
**Then** it returns `context.Canceled` deterministically

### Requirement: Rebalance shares the RecoveryQoS budget

Rebalance shed/placement/domain passes SHALL wait and acquire through the
`RecoveryRebalance` class when QoS is enabled; defaults (disabled/unlimited)
SHALL preserve behavior; `[rebalance] max_bandwidth_mbps` remains.

#### Scenario: Paused QoS skips rebalance pass

**Given** paused QoS and a cancelled context
**When** `runPass` runs
**Then** the pass does not execute

#### Scenario: Unpaused QoS runs pass

**Given** unpaused QoS
**When** `runPass` runs
**Then** the pass executes and releases its slot

### Requirement: Disabled disk threshold allows resume

When `disk_pause_percent=0`, disk state SHALL NOT block resume; pause/resume
hysteresis still uses latency thresholds.

#### Scenario: Resume with disk gate disabled

**Given** `disk_pause_percent=0`, paused by latency, and latency below resume
threshold
**When** foreground is observed
**Then** background work resumes
