# Configurable P2P Transport Timeouts; QUIC Dial Consistency

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1421

Let operators tune P2P transport deadlines per deployment and make QUIC dialing
honour the same dial timeout as TCP.

## ADDED Requirements

### Requirement: Configurable P2P Deadlines

The P2P TCP transport SHALL use `[p2p] write_timeout` and `[p2p] read_timeout`
for its RPC deadlines.

#### Scenario: WAN write timeout
**Given** `write_timeout=20`
**When** a P2P RPC is written to a peer
**Then** the write deadline is 20 seconds

### Requirement: Defaults Preserve Behavior

Absent keys SHALL keep 5 s writes and 30 s reads.

#### Scenario: Existing config
**Given** no timeout keys
**When** the P2P transport starts
**Then** deadlines behave exactly as before

### Requirement: Invalid Values Are Refused

Non-positive or non-integer values SHALL fail at load.

#### Scenario: Zero write timeout
**Given** `write_timeout=0`
**When** the config loads
**Then** loading fails with EINVAL

### Requirement: QUIC Uses the Configured Dial Timeout

The QUIC data dial SHALL use `[server] dial_timeout`.

#### Scenario: Custom dial timeout
**Given** `dial_timeout=3`
**When** a QUIC connection is dialed
**Then** the dial context expires after 3 seconds
