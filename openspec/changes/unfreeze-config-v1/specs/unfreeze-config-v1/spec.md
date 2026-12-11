# Unfreeze Rebalance and Admission Scheduling Knobs

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1406

## Purpose

Let operators tune scheduling behaviour without rebuilding, while keeping the
historical defaults for every existing configuration.

## Requirements

### Requirement: Configurable Scheduling Bounds

The admission interval and the rebalance saturation thresholds, scan cap, probe
concurrency, and pass budget are read from configuration.

#### Scenario: Tuned cluster
**Given** a config that raises `peer_inflight_saturated` and lowers
`domain_probe_scan_cap`
**When** the daemon loads
**Then** scheduling uses those values instead of the source constants

### Requirement: Defaults Preserve Behavior

Absent keys keep the previous constants, so an existing config behaves exactly
as before.

#### Scenario: Old config
**Given** a config with no new keys
**When** the daemon loads
**Then** the effective values are 95%, 1000, 64, 8, 10 s, and 10 s

### Requirement: Invalid Values Are Refused

Out-of-range values fail at load with an explicit error naming the key.

#### Scenario: Zero scan cap
**Given** `domain_probe_scan_cap=0`
**When** the config loads
**Then** loading fails with EINVAL instead of silently running a no-op pass
