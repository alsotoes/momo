# Native Protocol Control Deadlines and Progress-Aware Copies

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1434

Make native TCP/QUIC control deadlines operator-configurable with historical
defaults, enforce them reliably, and replace size-estimated copy deadlines
with a progress-aware idle bound.

## ADDED Requirements

### Requirement: Configurable Native Deadlines

The server SHALL parse positive `[server] native_control_timeout` and
`[server] native_operation_timeout` values (seconds), defaulting to 5 and 10.

#### Scenario: Overrides
**Given** `native_control_timeout=20` and `native_operation_timeout=45`
**When** the config loads
**Then** the resolved control deadline is 20 s and operation deadline is 45 s

#### Scenario: Invalid values
**Given** a zero, negative, or non-integer value
**When** the config loads
**Then** loading fails with EINVAL

### Requirement: Historical Defaults

Absent keys and direct communicator constructors SHALL keep 5 s control,
10 s operation, and 30 s idle timeouts.

#### Scenario: Absent keys
**Given** no `[server]` timeout overrides
**When** a native communicator is created
**Then** its deadlines match the historical constants

### Requirement: Factory Wiring

`ProtocolFactory` SHALL apply configured values to native communicators on
listen/accept and dial.

#### Scenario: Listener and dialer
**Given** configured native timeouts
**When** a `momo-tcp` or `momo-quic` connection is accepted or dialed
**Then** the communicator uses the configured values

### Requirement: Deadline Precedence

An explicit read/write operation deadline SHALL take precedence over the
rolling idle refresh, while an absolute handshake/metadata deadline still
caps both.

#### Scenario: Control deadline shorter than idle
**Given** a 50 ms control deadline and a 5 s idle timeout
**When** a read or write stalls
**Then** it fails at the control deadline, not the idle timeout

#### Scenario: Absolute deadline remains dominant
**Given** an absolute deadline earlier than the operation deadline
**When** a read or write stalls
**Then** it fails at the absolute deadline

### Requirement: Progress-Aware Copy Bound

Payload copies SHALL use the rolling idle timeout on progress and SHALL NOT
use the `5 s + 1 s/MB` absolute heuristic.

#### Scenario: Slow progressing copy
**Given** a copy that keeps making progress within the idle window
**When** total copy time exceeds the old heuristic
**Then** the copy succeeds

#### Scenario: Stalled copy
**Given** a copy that stops making progress
**When** the idle timeout elapses
**Then** the copy fails
