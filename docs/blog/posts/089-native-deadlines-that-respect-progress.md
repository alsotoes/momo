---
title: "Native Deadlines That Respect Progress"
date: "2026-12-14T22:07:37Z"
draft: false
post_type: architecture
tags:
  - configuration
  - transport
  - performance
categories:
  - transport
summary: "momo-tcp and momo-quic hardcoded 5 s and 10 s control deadlines and estimated copy time from object size. The deadlines are now configurable with historical defaults, enforced even through the idle-timeout wrapper, and payload copies use a progress-aware idle bound instead of a size heuristic."
artifacts:
  - {type: spec, path: openspec/changes/native-control-timeouts-v1}
  - {type: adr, path: docs/adr/0128-native-control-timeouts-v1.md}
  - {type: issue, id: "1434"}
related: ["088-fuse-writes-should-not-fit-in-ram", "086-gossip-needs-its-own-timeouts", "090-http-headers-and-quic-accepts-need-bounds"]
difficulty: "intermediate"
pattern: "configurable-deadline-with-progress-bound"
teaches:
  - "Why size-estimated copy timeouts are a poor progress bound"
  - "How explicit operation deadlines should interact with a rolling idle timeout"
  - "How to unfreeze a hardcoded network value without changing defaults"
---

The native wire protocol had two kinds of fixed time: five or ten seconds for
control reads and writes, and a copy deadline computed as `5 s + 1 s/MB`.
Both looked reasonable on a rack and failed badly on a WAN, where a large
metadata frame or a slow but progressing link can exceed the guess.

## Separate short control from longer operations

Two new optional `[server]` keys expose the family with the old values as
defaults:

- `native_control_timeout` (default 5 s) bounds short control reads/writes and
  short operations such as list propagation.
- `native_operation_timeout` (default 10 s) bounds longer work such as OPRF
  evaluation/read and delete lease acquisition.

Absent keys keep the historical behavior. The values are threaded through the
protocol factory for both accepted and dialed TCP/QUIC connections; direct
constructors used by tests keep the same defaults.

## A deadline only works if it is not overwritten

`IdleTimeoutConn` refreshes its rolling deadline from progress on every read
and write. Previously a direct stream `SetWriteDeadline(5s)` could be replaced
by the rolling 30 s idle deadline on the next write, so the configured control
bound was not actually enforced. The wrapper now stores explicit read/write
operation deadlines, applies them immediately, and computes the earliest of:

1. the rolling idle deadline,
2. the absolute connection deadline (handshake/metadata), and
3. the explicit operation deadline.

Progress still refreshes the idle bound; an explicit control deadline still
wins while it is set. Tests prove that a short control deadline fires before
idle, that clearing it returns to the idle bound, and that an earlier absolute
deadline still caps both.

## Copy from progress, not size

The `5 s + 1 s/MB` copy deadline was an estimate, not a measurement. It is
removed. Payload copies clear any previous control write deadline and run on
the rolling idle timeout: each successful write is progress and keeps the
transfer alive, while a stalled transfer fails after the idle window. The
default stall detection therefore uses the existing `idle_timeout` (30 s)
rather than the old heuristic; operators can lower it for faster dead-peer
detection or raise it for quiet links.

## Security and failure modes

- Every deadline remains finite; no slowloris window is removed.
- Raising a native timeout weakens stall detection for that control family.
  Lowering it too far drops healthy WAN control operations.
- A configured control deadline longer than `idle_timeout` is still capped by
  the rolling idle bound; raise `idle_timeout` together if both need to be long.
- The copy change affects failure latency, not successful throughput: a
  stalled small transfer can wait up to `idle_timeout` before failing.

## Verification

- Config defaults, overrides, and zero/negative/non-integer rejection.
- Factory injection checked for TCP and QUIC.
- `IdleTimeoutConn` operation-deadline precedence and clearing tests.
- Slow progressing native writes succeed past the old heuristic; stalled
  writes fail at the idle timeout.
- Full transport/server suites, `-race`, vet, fmt, lint, and vendor parity.

## References / Dig deeper

- Spec: `openspec/changes/native-control-timeouts-v1/`
- ADR: `docs/adr/0128-native-control-timeouts-v1.md`
- Issue: [#1434](https://github.com/alsotoes/momo/issues/1434)
- Umbrella: [#1403](https://github.com/alsotoes/momo/issues/1403)
