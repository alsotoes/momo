---
title: "HTTP Headers and QUIC Accepts Need Bounds Too"
date: "2026-12-14T23:07:07Z"
draft: false
post_type: architecture
tags:
  - configuration
  - transport
  - s3
  - sentinel
categories:
  - transport
summary: "The S3 gateway and QUIC listener still relied on fixed 10 s and 30 s deadlines after native control timeouts became configurable. Both bounds are now operator-tunable with finite ranges and historical defaults."
artifacts:
  - {type: spec, path: openspec/changes/s3-quic-timeouts-v1}
  - {type: adr, path: docs/adr/0131-s3-quic-timeouts-v1.md}
  - {type: issue, id: "1436"}
related: ["089-native-deadlines-that-respect-progress", "086-gossip-needs-its-own-timeouts", "091-measuring-replication-order-in-the-right-units"]
difficulty: "intermediate"
pattern: "bounded-configurable-deadline"
teaches:
  - "Why a timeout key must stay within a bounded range"
  - "How per-communicator deadlines replace package-global test hooks"
  - "How listener accept timeouts cover both connection and stream waits"
---

A timeout that is right for a local rack is often wrong for a slow client on
the other side of a WAN. The previous round of work made the native control
deadlines configurable, but the S3 gateway and the QUIC listener were left with
two fixed values: ten seconds for an HTTP header read and thirty seconds for
accepting a QUIC connection or stream. Both values protect the server from
clients that never finish, and both can reject legitimate slow clients.

## Why one global number is not enough

The S3 gateway used a single package-level header timeout for every request and
response header read. Clients and servers share one process, so changing that
number for one slow external client changed it for everyone, and tests had to
mutate package state to exercise a short deadline. The deadline was also not a
configuration choice: an operator facing a high-latency link had no safe knob.

The QUIC listener had the same shape. Its `Accept` method waited on a fixed
thirty-second context for a new connection and then another fixed thirty-second
context for the client to open a stream. A stalled accept held the listener
goroutine without any operator control.

## A bounded knob, not an infinite wait

Two configuration keys now expose the bounds while keeping the historical
defaults:

- `[s3] read_header_timeout` defaults to ten seconds and accepts one to sixty
  seconds.
- `[server] quic_accept_timeout` defaults to thirty seconds and accepts one to
  three hundred seconds.

The ranges are deliberate. Removing the deadline would reopen the slowloris
and resource-holding failure modes the constants existed to stop. A very large
S3 header timeout widens the slowloris window; a very large QUIC accept timeout
keeps listener resources busy on idle attempts. Explicit out-of-range or
non-integer values fail configuration loading instead of silently falling back.

The S3 timeout belongs to the communicator instance rather than a package
global. Direct construction still produces the historical ten-second default;
the protocol factory injects the configured value for both `s3-tcp` and
`s3-quic`. The QUIC listener stores its accept bound when the factory creates
it, and uses the same value for the connection accept wait and the stream
accept wait.

## What the code changed

The S3 communicator reads its own header timeout field for every HTTP request
and response header deadline, so all handshake, metadata, ACK, and OPRF response
reads share the configured bound without touching shared state. The QUIC
listener computes its accept timeout once per `Accept` call and applies it to
both contexts; a stream that never arrives closes the connection after the
same bound.

The tests cover the defaults, overrides, boundary values, and invalid ranges.
A slow-header test proves that a configured short bound fires instead of the
default ten seconds, and a listener test proves that the accept call returns at
the configured bound for both a missing connection and a connection that opens
no stream.

## Security and failure modes

Finite bounds are a security invariant, aligned with the Sentinel mindset in
[docs/CORE/STANDARDS.md](../../CORE/STANDARDS.md): a client must not be able to
hold a header read or accept wait open forever.

- Every deadline remains finite and within a bounded range; no slowloris or
  stalled-accept window is removed.
- Raising the S3 header timeout weakens slowloris protection for slow clients;
  raising the QUIC accept timeout keeps resources on idle accepts longer.
- Lowering either value can reject legitimate slow handshakes or external
  clients. The defaults match the previous constants, so existing configs keep
  their behavior until an operator opts in.
- Only explicit configuration changes the values; there is no runtime reload.
  A restart is required after editing either key.

## Verification

- Config parsing tests cover defaults, overrides, bounds, and invalid values.
- Factory injection tests cover `s3-tcp`, `s3-quic`, and the QUIC listener.
- Slow S3 header and QUIC connection/stream accept tests validate the
  configured bounds.
- Full transport and common suites, race detection, vet, formatting, lint, and
  vendor parity pass.

## References / Dig deeper

- Spec: `openspec/changes/s3-quic-timeouts-v1/`
- ADR: `docs/adr/0131-s3-quic-timeouts-v1.md`
- Issue: [#1436](https://github.com/alsotoes/momo/issues/1436)
- Umbrella: [#1403](https://github.com/alsotoes/momo/issues/1403)
- Related: [#1434](https://github.com/alsotoes/momo/issues/1434)
