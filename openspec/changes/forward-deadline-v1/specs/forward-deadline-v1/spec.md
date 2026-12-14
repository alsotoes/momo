# Size-Aware Replication Forwarding Deadline

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1419

Let replication forwarding wait long enough for large objects without letting
an unresponsive forwarder block a handler indefinitely.

## ADDED Requirements

### Requirement: Size-Aware Deadline

The server SHALL compute the forwarding wait as `base + size / min_rate`,
capped at `max_timeout`.

#### Scenario: Large object on a slow link
**Given** defaults (30 s, 10 MiB/s, 600 s cap)
**When** a 1 GiB object is forwarded
**Then** the wait is about 132 s instead of 30 s

#### Scenario: Cap
**Given** a 10 GiB object with the same defaults
**When** the deadline is computed
**Then** it is capped at 600 s

### Requirement: Defaults Preserve Small-Object Behavior

Absent keys SHALL keep the historical 30 s wait for objects at or below
~300 MiB.

#### Scenario: Small object
**Given** no forwarding keys
**When** a 10 MiB object is forwarded
**Then** the wait is the 30 s base

### Requirement: Scaling Can Be Disabled

`replication_forward_min_rate=0` SHALL restore a fixed base deadline.

#### Scenario: Fixed deadline
**Given** `replication_forward_min_rate=0`
**When** any object is forwarded
**Then** the wait is `replication_forward_timeout`

### Requirement: Invalid Values Are Refused

The loader SHALL reject a non-positive base, a negative rate, or a cap below
the base.

#### Scenario: Cap below base
**Given** `replication_forward_timeout=60` and `replication_forward_max_timeout=30`
**When** the config loads
**Then** loading fails with EINVAL
