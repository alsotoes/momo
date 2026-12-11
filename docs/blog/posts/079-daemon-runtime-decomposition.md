---
title: "The 933-Line Function You Cannot Touch"
date: "2026-10-09T09:00:00Z"
draft: false
post_type: architecture
tags:
  - refactoring
  - lint
  - complexity
  - server
categories:
  - storage
summary: "A complexity gate that measures only changed functions sounds fair until one function is 933 lines. Then every fix you need to make there is the one you are forbidden to make. The way out is not a nolint directive; it is moving the boundaries."
artifacts:
  - {type: spec, path: openspec/changes/daemon-runtime-decomposition}
  - {type: adr, path: docs/adr/0095-daemon-runtime-decomposition.md}
  - {type: issue, id: "1395"}
related: ["067-the-controller-that-left-node-zero", "068-mode-changes-from-any-node", "080-the-knobs-you-cannot-turn"]
difficulty: "advanced"
pattern: "complexity-gate-unblock"
teaches:
  - "Why a new-code complexity gate blocks edits to a legacy hotspot"
  - "How to extract a daemon into a runtime without changing behavior"
  - "Why the extraction lands atomically, not in tidy small steps"
---

Our lint and Sonar gate measure cognitive complexity on *changed* functions,
at 15. That is the right policy for new code: it stops the slow accretion of
tangled branches while leaving old code alone. It has one sharp edge. If a
function is already far over the budget, the moment you touch it, it counts as
changed — and every edit you need to make there fails CI.

`Daemon`, the server's boot-and-serve function, was 933 lines with cognitive
complexity 399. It worked. It was also the place the next feature had to go,
which made it the one place we could not write.

## The temptation

The fast fix is `//nolint:gocognit` on the function. It is also a small lie:
the threshold exists because a function that large is where bugs hide, and
silencing the finding keeps the hazard while removing the warning. The rules
here are explicit that a threshold is never raised or muted to hide a
hotspot. So the finding stays, and the function has to get smaller.

## Move the boundaries, keep the behavior

The decomposition is mechanical if you refuse to change anything else:

- `Daemon` validates its inputs, builds a `daemonRuntime`, and runs it.
- The runtime owns the listener, store, rebuild source, metrics, secrets,
  P2P handles, OPRF service, and the admission controller — everything the
  closures used to capture.
- Boot splits into storage/tenancy, telemetry, cluster, and the accept loop.
- Each connection runs through `serveConnection`: admission, handshake and
  mode resolution, metadata validation, dedup, placement, then the per-mode
  replication path.
- Forwarding moves into a `replicationJob` with a small `forwardTracker` that
  owns the wait group, the durable-ACK counter, and the bounded wait.

None of the semantics move. The same log lines print in the same order. The
same errors are returned. The success ACK still waits until forwarding and the
write quorum pass. The existing tests — propagation, stale timestamps, clock
skew, versioning, degraded reads — pass without a single edit, which is the
whole proof that this was a boundary change and not a behavior change.

## Why one big diff

The obvious advice is "extract in small steps." It does not work here. Every
intermediate step leaves `Daemon` changed and still over the budget, so the
intermediate step fails the gate too. The extraction has to land in one pass
that leaves all the pieces under 15. The safety net is not the diff size; it
is the untouched test suite and the E2E runs that exercise the daemon for real.

That trade is worth naming: a large atomic refactor is worse to review than a
small one, but it is the only shape the gate permits. The reward is that the
next feature in this file costs a normal diff instead of an exemption.

## References / Dig deeper

- Spec: `openspec/changes/daemon-runtime-decomposition/`
- ADR: `docs/adr/0095-daemon-runtime-decomposition.md`
- Issue: [#1395](https://github.com/alsotoes/momo/issues/1395)
- Code: `src/server/daemon_runtime.go`, `src/server/server.go`
- Parent effort: [#1149](https://github.com/alsotoes/momo/issues/1149)
