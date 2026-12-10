---
title: "Proving Failover Without Mocks"
date: "2026-10-07T09:01:08Z"
draft: false
post_type: architecture
tags:
  - coordination
  - failover
  - testing
  - sentinel
categories:
  - p2p
summary: "Unit tests with a fake lease granter proved the election logic and still could not prove the wiring. The only way to know a holder's death hands the role to another node is to kill a real daemon and watch."
artifacts:
  - {type: spec, path: openspec/changes/distributed-coordination-v1}
  - {type: adr, path: docs/adr/0065-distributed-coordination-v1.md}
  - {type: issue, id: "1144"}
  - {type: pr, id: "1384"}
related: ["067-the-controller-that-left-node-zero", "068-mode-changes-from-any-node", "064-failing-over-coordination-in-seconds"]
difficulty: "intermediate"
pattern: "kill-the-real-process"
teaches:
  - "Why a fake granter cannot prove election wiring"
  - "How to assert failover with a deadline instead of a sleep"
  - "Why ephemeral ports make an E2E suite safe to run in parallel"
---

The metrics controller is the component that decides when the cluster changes
replication mode. Electing it by lease removed the node-0 single point of
failure, and the unit tests covered the parts: acquire, renew, stand down,
resume the persisted mode, stay down while acquisition fails.

Every one of those tests used a fake lease granter. They proved the state
machine. They could not prove that three independently started daemons,
talking over real sockets, would agree on one holder — and that killing that
holder would hand the role to a different node before the cluster went stale.

## The real problem

Distributed behavior is mostly wiring. The election loop has to be installed
during bootstrap, the lease RPCs have to be routed by the gossiper, the mode
store has to be passed into the metrics loop, and the ports have to be the ones
the peers dial. A fake granter skips all of it. The first time we ran three
real daemons, that is exactly where the surprises were.

## Why the obvious test failed

The first version pinned the usual E2E ports (`4440`, `4450`, `5550`). That
works when the suite runs alone and fails the moment another E2E job shares the
machine — the second daemon cannot bind, gossip never converges, and the test
fails for a reason that has nothing to do with coordination. It also made the
suite unsafe to parallelize in CI.

## The solution: kill the real process

`make test-e2e-failover` builds the binary, allocates OS-assigned ports, writes
a config with `[p2p] enabled=true` and `[coordination] enabled=true`, and starts
three daemons. Then it asserts the claims directly:

1. **One holder.** Wait until exactly one daemon logs
   `became metrics controller`, giving up after a fixed number of polls rather
   than sleeping a guessed interval.
2. **Propagation within 5s.** Run the same `-imp repl -mode 1` command an
   operator would, then poll every node's persisted
   `<data>/coordination/replication_mode` until all three read `1`. Each node
   records what it observed, so the file is the cluster's mode, not a guess.
3. **Failover within 4× TTL.** `kill -9` the holder, then wait for a *different*
   node to log that it became the controller. With a 2s TTL the assertion is
   tight enough to catch a stuck election and loose enough not to flake.
4. **Repeated failure.** Restart the first victim, kill the new holder, and
   assert a third node takes over. Self-healing is only real if it survives a
   second failure.
5. **No quorum, no split brain.** Kill the remaining peer so one node is left
   alive and assert it does not log a new acquisition. A lease needs a majority
   of the configured cluster, not of whoever is reachable.

Ports come from the kernel, not a constant:

```bash
# Hold the single ports open so the kernel cannot hand out a duplicate,
# then find a gossip base whose next two ports are also free (bootstrap
# derives each node's port as base+id).
singles = [bind_free() for _ in range(6)]
```

> **Pattern: Kill the Real Process**
> A fake proves the state machine; a real process proves the wiring. When the
> claim is "the cluster survives a failure", the test must cause the failure
> and watch the cluster, not assert that a callback was called.
>
> **Applies when** the behavior crosses process, socket, or timing boundaries.
> **Doesn't apply** to pure logic, where a fake is faster and more precise.

## Verification

- Run repeatedly with dynamic ports: holder order varied (e.g. `0→1→0`);
  mode propagation ≤5s and no split brain in every run.
- Local switch apply (`BenchmarkReplicationModeSwitch`) measured ~40 ns/op with
  0 allocs — orders of magnitude under the 100ms target; persistence and
  propagation are the slow, disk/network stages and are covered above.
- The script prints all daemon logs and exits nonzero on any missed deadline, so
  a failure is diagnosable without rerunning.

## Failure modes and guards

- **Fixed deadlines, not sleeps.** Every wait is a bounded poll; a slow machine
  fails the assertion instead of hanging.
- **No quorum, no takeover.** If two of three nodes die, the survivor must *not*
  become holder. The suite counts the survivor's acquisitions before and after
  the isolation and asserts the count is unchanged.
- **Ephemeral ports.** The suite is safe beside the other E2E jobs; there is no
  fixed port to collide with.

This is the 🛡 Sentinel mindset applied to tests: the failure path is the
product, so it gets exercised for real, in the same spirit as
[docs/CORE/STANDARDS.md](../../STANDARDS.md).

## When not to use this

Real-process E2E is slow and environment-sensitive. Keep it for the claims that
only exist across processes: election, propagation, failover. Unit tests remain
the right tool for the state machine, and they stay fast enough to run on every
keystroke.

## References / Dig deeper

- Spec: `openspec/changes/distributed-coordination-v1/`
- ADR: `docs/adr/0065-distributed-coordination-v1.md`
- Issue: [#1144](https://github.com/alsotoes/momo/issues/1144)
- PR: [#1384](https://github.com/alsotoes/momo/pull/1384)
- Code: `.github/scripts/test-e2e-failover.sh`, `Makefile` (`test-e2e-failover`)
- Prior narrative: `067-the-controller-that-left-node-zero`,
  `068-mode-changes-from-any-node`, `064-failing-over-coordination-in-seconds`
