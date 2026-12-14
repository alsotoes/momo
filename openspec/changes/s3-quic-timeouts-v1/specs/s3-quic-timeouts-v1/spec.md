# S3 Request-Header and QUIC Accept Timeouts

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1436

Make the remaining hardcoded S3 request-header and QUIC listener accept
deadlines operator-configurable with bounded ranges and historical defaults,
while keeping every deadline finite.

## ADDED Requirements

### Requirement: Configurable S3 Request-Header Timeout

The server SHALL parse `[s3] read_header_timeout` as a positive integer number
of seconds with default 10 and valid range 1..60. Absent keys SHALL keep 10 s;
explicit invalid or out-of-range values SHALL fail loading with EINVAL.

#### Scenario: Default
**Given** no `[s3] read_header_timeout` key
**When** the config loads and an S3 communicator is created
**Then** its header timeout is 10 s

#### Scenario: Override
**Given** `[s3] read_header_timeout=25`
**When** the config loads
**Then** the resolved S3 header timeout is 25 s

#### Scenario: Invalid values
**Given** `read_header_timeout` is zero, negative, non-integer, or above 60
**When** the config loads
**Then** loading fails with EINVAL

### Requirement: S3 Header Deadline Enforcement

The S3 communicator SHALL apply its configured header timeout to every HTTP
request and response header read on its connection, and SHALL NOT remove the
deadline. Direct `NewS3Communicator` construction SHALL keep the 10 s
historical default.

#### Scenario: Slow header with configured bound
**Given** an S3 communicator with a short configured header timeout
**When** a client stalls while sending request headers
**Then** the header read fails at the configured timeout

#### Scenario: Default direct constructor
**Given** `NewS3Communicator` is called without factory configuration
**When** it reads headers
**Then** it uses the 10 s historical default

### Requirement: Configurable QUIC Accept Timeout

The server SHALL parse `[server] quic_accept_timeout` as a positive integer
number of seconds with default 30 and valid range 1..300. Absent keys SHALL
keep 30 s; explicit invalid or out-of-range values SHALL fail loading with
EINVAL. `QUICListener.Accept` SHALL use the configured value for both
connection acceptance and stream acceptance.

#### Scenario: Default
**Given** no `[server] quic_accept_timeout` key
**When** a QUIC listener accepts a connection or stream
**Then** the bound is 30 s

#### Scenario: Override
**Given** `[server] quic_accept_timeout=5`
**When** a QUIC listener accepts a connection or stream
**Then** the accept bound is 5 s

#### Scenario: Invalid values
**Given** `quic_accept_timeout` is zero, negative, non-integer, or above 300
**When** the config loads
**Then** loading fails with EINVAL

### Requirement: Factory Wiring and Compatibility

`ProtocolFactory` SHALL inject configured S3 header and QUIC accept timeouts
for all protocol surfaces: `s3-tcp`, `s3-quic`, and the `momo-quic`/`s3-quic`
listener paths. Direct constructors without factory configuration SHALL keep
historical defaults, and no wired path SHALL read the old package-global
hardcoded deadline instead of its configured value.

#### Scenario: S3 TCP and QUIC wiring
**Given** non-default `[s3] read_header_timeout`
**When** a `s3-tcp` or `s3-quic` communicator is accepted or dialed
**Then** it uses the configured header timeout

#### Scenario: Native and S3 QUIC listener wiring
**Given** non-default `[server] quic_accept_timeout`
**When** a QUIC listener accepts for either native or S3 QUIC
**Then** both connection and stream accepts use the configured timeout
