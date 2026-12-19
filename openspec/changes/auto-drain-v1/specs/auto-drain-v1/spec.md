# Hysteresis-Based Automatic Self-Drain (Apoptosis)

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1450

Add opt-in, bounded health-triggered self-drain that stops new writes,
keeps serving reads, migrates placement, and exits safely without data loss.

## ADDED Requirements

### Requirement: Opt-in bounded configuration

`[auto_drain]` SHALL default disabled with bounded interval, disk/memory/
goroutine/latency thresholds, sustain_samples, cooldown, and timeout; invalid
bounds SHALL fail load with `EINVAL`.

#### Scenario: Defaults disabled

**Given** no `[auto_drain]` section
**When** configuration loads
**Then** Enabled is false and bounded defaults are set

#### Scenario: Invalid bound refused

**Given** `disk_percent=101`
**When** configuration loads
**Then** loading fails with `EINVAL`

### Requirement: Hysteresis and fail-safe sampling

The controller SHALL trigger only after `sustain_samples` consecutive unhealthy
samples; a healthy sample resets the streak. Invalid or contradictory
telemetry (NaN/Inf/negative or sampler error) SHALL reset the streak and never
trigger. Cooldown SHALL suppress retries after an aborted drain.

#### Scenario: Hysteresis before trigger

**Given** sustain_samples=3 and sustained disk pressure
**When** Evaluate runs twice
**Then** no drain occurs; the third sample drains

#### Scenario: Healthy resets streak

**Given** two unhealthy samples
**When** a healthy sample arrives
**Then** the consecutive count is zero

#### Scenario: Invalid telemetry is ignored

**Given** NaN or negative samples or a sampler error
**When** Evaluate runs repeatedly
**Then** no drain triggers

### Requirement: Safe drain, migration, and abort

On trigger, the node SHALL mark itself draining (new writes rejected), mark
its placement node drained, and migrate under `timeout_seconds` while keeping
reads served. Migration failure or timeout SHALL abort fail-safe: clear
draining and placement drained marks, increment aborts, and start cooldown. On
success SHALL close the listener and stop accepting.

#### Scenario: Migration failure aborts safely

**Given** a failing migration
**When** the drain triggers
**Then** draining is false, the node is not marked drained, aborts increments,
and cooldown blocks immediate retry

#### Scenario: Drained node excluded from placement

**Given** a node marked drained
**When** placement runs
**Then** that node is never selected

### Requirement: Cluster visibility and telemetry

Self-drain state SHALL be published via bounded gossip `MsgDrain` and exposed
in `/health/detailed` `auto_drain` plus `momo_auto_drain_*` metrics. Peers
SHALL update their placement map from the advertisement.

#### Scenario: Metric and health counters

**Given** trigger/completion/abort counts and draining state
**When** metrics are scraped and health is read
**Then** both reflect the values

#### Scenario: Drain advertisement validation

**Given** a malformed drain payload
**When** decoded
**Then** decoding fails with `EBADMSG`
