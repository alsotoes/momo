# Gossip Heartbeat Compression

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1618

Compress large gossip heartbeat payloads for peers that advertise support while
keeping mixed-version clusters and rejecting malformed input.

## ADDED Requirements

### Requirement: Capability trailer and compressed heartbeat

`HeartbeatPayload` SHALL carry an optional `MCP1` capability trailer that
older decoders ignore. A sink node SHALL send `MsgHeartbeatGzip` to peers that
advertised `GossipCapHeartbeatGzip` when the encoded payload is at least 256
bytes and compression makes it smaller; all other peers SHALL receive
`MsgHeartbeat`.

#### Scenario: Capable and legacy peers

**Given** a heartbeat payload >= 256 bytes and peers with and without the
capability bit
**When** sendHeartbeat runs
**Then** capable peers receive MsgHeartbeatGzip and legacy peers receive MsgHeartbeat

#### Scenario: Small payload stays plain

**Given** a heartbeat payload below the threshold
**When** sendHeartbeat runs
**Then** every peer receives plain MsgHeartbeat

### Requirement: Bounded decompression

Decompression SHALL cap output at 1 MiB and reject malformed or oversized
compressed payloads with EBADMSG, counting rejections.

#### Scenario: Zip bomb rejected

**Given** a gzip payload expanding beyond 1 MiB
**When** the receiver handles MsgHeartbeatGzip
**Then** it is rejected with EBADMSG and counted, without processing peers
