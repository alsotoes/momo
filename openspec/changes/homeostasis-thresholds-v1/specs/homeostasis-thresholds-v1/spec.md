# Configurable Homeostasis Watermarks and Throttle Factors

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1417

Let operators tune when and how hard the admission controller sheds
connections, without changing the defaults for existing deployments.

## ADDED Requirements

### Requirement: Configurable Watermarks

The server SHALL read CPU/memory watermarks from `[server]` and use them in
`UpdateMetrics`.

#### Scenario: Dedicated storage node
**Given** `homeostasis_moderate_water=95` and `homeostasis_critical_water=99`
**When** CPU is 85%
**Then** the admission limit stays at full capacity

#### Scenario: Memory-tight host
**Given** `homeostasis_moderate_water=60` and `homeostasis_critical_water=70`
**When** memory is 75%
**Then** the admission limit drops to `homeostasis_critical_limit` percent of capacity

### Requirement: Configurable Limits

The resulting admission limit SHALL be the configured percentage of the probed
capacity for the moderate and critical tiers.

#### Scenario: Custom limits
**Given** `homeostasis_moderate_limit=70` and `homeostasis_critical_limit=40`
**When** pressure crosses the moderate and then critical watermarks
**Then** the limit is 70% and then 40% of capacity

### Requirement: Defaults Preserve Behavior

Absent keys SHALL behave exactly as before: 80/90 watermarks and 50%/25%
limits.

#### Scenario: Existing config
**Given** no homeostasis keys
**When** the daemon starts
**Then** admission shedding behaves as in the previous release

### Requirement: Invalid Values Are Refused

The loader SHALL reject unordered or out-of-range watermarks and limits,
naming the key family.

#### Scenario: Inverted watermarks
**Given** `homeostasis_moderate_water=95` and `homeostasis_critical_water=90`
**When** the config loads
**Then** loading fails with EINVAL
