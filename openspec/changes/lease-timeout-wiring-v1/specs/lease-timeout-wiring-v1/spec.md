# lease_timeout Wiring

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1636

The documented `[p2p] lease_timeout` key SHALL control the S3 delete lease
duration instead of being refused at load.

## ADDED Requirements

### Requirement: lease_timeout config

`[p2p] lease_timeout` SHALL be accepted with valid range 1..3600 seconds and
default 10 when unset; values outside the range SHALL fail config load with
`EINVAL` naming the key.

#### Scenario: Configured timeout reaches the delete lease

**Given** lease_timeout = 45
**When** the daemon starts with P2P and an S3 communicator
**Then** the S3 delete lease is acquired for 45s

#### Scenario: Invalid value refused

**Given** lease_timeout = 0 or 3601
**When** config loads
**Then** the load fails with EINVAL naming lease_timeout

#### Scenario: Native path unchanged

**Given** a native delete request
**When** its lease is acquired
**Then** the caller-supplied operation timeout is used
