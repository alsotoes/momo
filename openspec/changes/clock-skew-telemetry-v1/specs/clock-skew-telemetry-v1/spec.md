# Replication Clock-Skew Telemetry

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1447

Expose the replication-mode clock-skew guard's observations and refusals as
bounded Prometheus and health telemetry while keeping the ten-minute guard and
all apply semantics unchanged.

## ADDED Requirements

### Requirement: Observed future skew is recorded

`ReplicationState` SHALL record the maximum positive future skew
(`timestamp - now`) observed on every apply attempt with a non-zero timestamp.
The recorded value SHALL be monotonic and SHALL NOT trigger any behavior change.

#### Scenario: Future timestamp within or beyond the guard updates the maximum

**Given** a fresh `ReplicationState`
**When** an update arrives with a timestamp 2 seconds ahead of `now`
**And** a later update arrives with a timestamp 11 minutes ahead of `now`
**Then** the max observed skew is 11 minutes
**And** the second update is refused because it exceeds the ten-minute guard

#### Scenario: Past timestamps do not produce positive skew

**Given** a fresh `ReplicationState`
**When** an update arrives with a timestamp before `now`
**Then** max observed skew remains zero

### Requirement: Skew refusals are counted with last timestamp and source

When an update's timestamp exceeds `now + maxReplicationClockSkew`, the state
SHALL increment the refusal count, record the refusal time, and record a
sanitized bounded source (the authenticated remote address when available).
Stale or duplicate timestamps SHALL NOT increment the skew refusal count.
The guard constant SHALL remain `10 * time.Minute` and the returned state /
applied flag SHALL remain unchanged.

#### Scenario: Beyond-skew refusal increments count and records source

**Given** a fresh `ReplicationState`
**When** an update 11 minutes in the future arrives from source `127.0.0.1:9000`
**Then** the update is refused
**And** the refusal count is 1
**And** the last refusal timestamp equals `now`
**And** the last refusal source is `127.0.0.1:9000`

#### Scenario: Stale update is not a skew refusal

**Given** a state with a newer applied timestamp
**When** an older timestamp arrives
**Then** the update is refused as stale
**And** the skew refusal count is unchanged

#### Scenario: Source is sanitized and bounded

**Given** an update beyond the skew with a source containing control characters
or excessive length
**When** the refusal is recorded
**Then** the stored source is sanitized and at most 128 bytes

### Requirement: Prometheus series expose skew and refusals

The metrics collector SHALL emit `momo_replication_clock_skew_seconds` (gauge,
max observed future skew), `momo_replication_clock_skew_refusals_total`
(counter, skew refusals), and
`momo_replication_clock_skew_last_refusal_timestamp_seconds` (gauge, Unix
seconds of last refusal). Series SHALL be emitted with zero values when no
provider is installed, SHALL carry no source label, and SHALL reflect the
current provider on each scrape.

#### Scenario: Scrape reflects observations and refusals

**Given** a metrics collector with a populated replication-state provider
**When** `/metrics` is scraped
**Then** the output contains the max skew seconds, refusal count, and last
refusal timestamp matching the provider
**And** no source value appears in the Prometheus output

#### Scenario: No provider emits zero series

**Given** a metrics collector without a replication-state provider
**When** `/metrics` is scraped
**Then** the three clock-skew series are present with zero values

### Requirement: /health/detailed exposes clock-skew block

The metrics collector SHALL include a `replication_clock_skew` object in
`/health/detailed` with `max_observed_skew_seconds`, `refusal_count`,
`last_refusal_unix_nano`, and `last_refusal_source` when a provider is
installed, and SHALL omit it when no provider is installed.

#### Scenario: Detailed health includes the block

**Given** a metrics collector with a populated provider
**When** `/health/detailed` is requested
**Then** the JSON contains the `replication_clock_skew` object with the
observed skew, refusal count, last refusal timestamp, and source
**And** the source is sanitized and bounded

#### Scenario: Detailed health omits the block without a provider

**Given** a metrics collector without a provider
**When** `/health/detailed` is requested
**Then** the JSON does not contain `replication_clock_skew`

### Requirement: Daemon wiring and control handler source

The daemon runtime SHALL install the replication-state telemetry provider on
its metrics collector. The change-replication control handler SHALL pass the
authenticated remote address as the source to `ReplicationState.applyFrom`.

#### Scenario: Handler refusal records the remote source

**Given** a mode-change handler and a future timestamp beyond the guard
**When** the handler applies the update
**Then** the refusal is counted and its last source equals the remote address

### Requirement: Protocol independence

The change SHALL NOT modify handshake, wire, or protocol behavior; it applies
to the native change-replication control channel and leaves S3/data paths
unchanged.

#### Scenario: Protocol parity is unchanged

**Given** any transport protocol
**When** replication-state updates are applied
**Then** no new wire field is sent or expected
