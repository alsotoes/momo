# Erasure-Coded Replication Mode (k+m)

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1427

Store large objects as k data plus m parity shards, survive any m shard losses,
and let any node reconstruct without a coordinator.

## ADDED Requirements

### Requirement: Mode 4 Configuration

The system SHALL support an erasure-coded replication mode with configurable k,
m, and shard size, validated at load.

#### Scenario: Default profile
**Given** no EC keys
**When** mode 4 is selected explicitly
**Then** objects are encoded as 4 data + 2 parity shards

#### Scenario: Invalid profile
**Given** `erasure_data_shards=0`
**When** the config loads
**Then** loading fails with EINVAL

### Requirement: Shard Placement

Shards SHALL be placed via CRUSH with the failure-domain spread of the existing
placement, and shard identity SHALL be derived from the object hash, index, and
EC parameters.

#### Scenario: Domain spread
**Given** k+m = 6 and six distinct failure domains
**When** an object is written
**Then** each shard lands in a distinct domain

#### Scenario: Insufficient domains
**Given** fewer domains than k+m
**When** an object is written
**Then** placement proceeds with shared domains and logs the degraded warning

### Requirement: Object Descriptor

Object metadata SHALL record the EC descriptor (k, m, shard size, original size,
shard keys) so later reads never depend on current configuration.

#### Scenario: Config changed after write
**Given** an object written with 4+2 and a cluster now configured 8+3
**When** the object is read
**Then** it is reconstructed using its stored 4+2 descriptor

### Requirement: Reconstruct From Any Node

A read SHALL succeed with any k verified shards fetched from their holders.

#### Scenario: m losses
**Given** an object with 4+2 shards and two shards unavailable
**When** a read reaches any node
**Then** the node reconstructs the object from the remaining four

#### Scenario: Below k
**Given** three of six shards remain
**When** the object is read
**Then** the read fails with a clear unrecoverable error and a metric

### Requirement: Repair and GC

Scrub/rebuild SHALL detect missing or corrupt shards and recompute them; GC
SHALL release every shard when the object is deleted.

#### Scenario: Lost shard
**Given** one shard is deleted out-of-band
**When** the rebuild loop runs
**Then** the shard is recomputed from k healthy shards and re-placed

### Requirement: Mixed-Mode Compatibility

Existing modes 0–3 SHALL remain unchanged; mode 4 writes are new objects and all
modes read per-object.

#### Scenario: Mixed objects
**Given** a cluster holding replicated and EC objects
**When** both are read
**Then** each uses its own descriptor and succeeds

### Requirement: Explicit Selection Only

The polymorphic controller SHALL NOT auto-select mode 4 in v1.

#### Scenario: Automatic ordering
**Given** a replication order without mode 4
**When** the controller changes modes
**Then** it never selects erasure coding
