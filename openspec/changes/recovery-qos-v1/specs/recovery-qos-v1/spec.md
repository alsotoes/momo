# Unified Background I/O QoS

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1439

One bounded scheduler for scrub, rebuild, rebalance and future EC repair that
prevents background work from starving foreground traffic while preserving
defaults.

## ADDED Requirements

### Requirement: Bounded opt-in configuration

`[recovery_qos]` SHALL default disabled with zero rates/concurrency (unlimited)
and hysteresis thresholds; invalid negative values or resume > pause SHALL fail
load with `EINVAL`.

#### Scenario: Default disabled

**Given** no `[recovery_qos]` section
**When** config loads
**Then** Enabled is false and rates/concurrency are zero

#### Scenario: Invalid bounds refused

**Given** `resume_latency_ms=20` and `pause_latency_ms=10`
**When** config loads
**Then** loading fails with `EINVAL`

### Requirement: Per-class rate and concurrency limits

Enabled QoS SHALL apply bounded token buckets per class (ops and bytes) and a
bounded concurrency semaphore to scrub and rebuild waits; rates above burst are
consumed in bounded chunks; waits honour context cancellation.

#### Scenario: Rate limits consume bursts in chunks

**Given** scrub_ops_per_sec=20 and a wait for 21 ops
**When** Wait runs
**Then** 20 ops are consumed immediately and the remaining op waits

#### Scenario: Cancellation returns context error

**Given** a full concurrency semaphore and a cancelled context
**When** Acquire runs
**Then** it returns the context error

### Requirement: Foreground-pressure hysteresis

Observing foreground latency or disk above pause thresholds SHALL pause
background work; work SHALL resume only when latency is at/below the resume
threshold and disk is below the disk pause threshold.

#### Scenario: Hysteresis between thresholds

**Given** pause_latency_ms=100 and resume_latency_ms=50
**When** latency drops to 70
**Then** background work remains paused until latency reaches 50 or below

### Requirement: Telemetry

The scheduler SHALL expose waits, bytes, throttled count, pause count, active
slots, paused state and hints via `momo_recovery_qos_*` metrics and an optional
`/health/detailed` `recovery_qos` block omitted when disabled.

#### Scenario: Metrics and health reflect state

**Given** an armed scheduler with waits and pause state
**When** metrics are scraped and health is read
**Then** both reflect the counters and paused state
