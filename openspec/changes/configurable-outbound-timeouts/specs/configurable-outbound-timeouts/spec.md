# Configurable Outbound Dial and Idle Timeouts

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1411

## Purpose

Let operators tune outbound connection behaviour per deployment without a
rebuild, while keeping the historical defaults.

## Requirements

### Requirement: Configurable Timeouts

Outbound dial and idle timeouts are read from `[server]` configuration.

#### Scenario: WAN deployment
**Given** `dial_timeout=30` and `idle_timeout=120`
**When** a peer connection is dialed
**Then** the dialer uses 30 s and the idle wrapper uses 120 s

### Requirement: Defaults Preserve Behavior

Absent keys keep 10 s dial and 30 s idle.

#### Scenario: Existing config
**Given** no timeout keys
**When** the daemon loads
**Then** outbound connections behave exactly as before

### Requirement: Invalid Values Are Refused

Zero or negative values fail at load.

#### Scenario: Zero dial timeout
**Given** `dial_timeout=0`
**When** the config loads
**Then** loading fails with EINVAL
