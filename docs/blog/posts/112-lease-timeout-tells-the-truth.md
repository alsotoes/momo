---
title: "The Config Key That Finally Tells the Truth by Working"
date: "2026-12-23T16:25:00Z"
draft: false
post_type: architecture
tags:
  - p2p
  - leases
  - configuration
categories:
  - p2p
summary: "Wire the long-refused [p2p] lease_timeout into the S3 delete lease with 1..3600 bounds, keep native deletes on their operation timeout, and let the old honest refusal retire."
artifacts: [{type: spec, path: openspec/changes/lease-timeout-wiring-v1}, {type: issue, id: "1636"}]
related: ["072-configuration-that-cannot-lie", "071-making-refusals-visible", "101-connection-capacity-from-buffers", "113-abort-stale-multipart-per-bucket", "114-snapshot-routes-where-the-client-is"]
difficulty: "intermediate"
pattern: "honest-knob-becomes-real"
teaches:
  - "Why a refused knob should retire only when a caller actually consumes it"
  - "How to bound a lease duration without breaking caller-supplied timeouts"
  - "Why the setter-with-default keeps mixed-version clusters safe"
---

`[p2p] lease_timeout` spent months as the most honest key in momo's config: it
was documented, visible in the reference file, and refused at load with
`ENOTSUP` and a link to the tracking issue. Post 072 called this the right
posture — a knob that silently does nothing is a correctness bug wearing a
config file's clothes. The S3 delete lease hardcoded 10 seconds regardless of
what operators wrote.

## When a Refusal Retires

A refusal is a promise: *this will do nothing, so we will not pretend
otherwise.* Retiring it means finding the one caller that should consume the
value and wiring exactly that path — nothing else. Two lease callers existed:

- The S3 delete lease, hardcoded `10 * time.Second`.
- The native delete lease, which takes the connection's operation timeout —
  deliberate semantics from the lease-adapter fix that made callers' timeouts
  authoritative (#666).

Wiring `[p2p] lease_timeout` into both would have changed native behavior that
was already correct. So the key retired its refusal on exactly one path: the
S3 delete lease. The native path keeps its operation timeout, and that split is
now documented where the timeout behavior is described.

## Bounds Before Behavior

An unbounded lease duration is a denial-of-service dial: a 360000-second lease
pins delete consensus for four days. The config loader now accepts
`lease_timeout` in `1..3600` seconds and fails with `EINVAL` naming the key
outside that range. Unset keeps the old default, 10. The pattern matches every
other bounded knob in the `[p2p]` section — phi thresholds, tunable fanouts,
scatter-gather timeouts — so operators meet one validation style everywhere.

## The Setter-With-Default Seam

The communicator keeps a `deleteLeaseTimeout` field whose zero value *means*
the 10-second package default. The daemon wires the configured value through
`SetDeleteLeaseTimeout` next to the existing lease-adapter injection; a
non-positive setter call is ignored rather than clearing the default. That
gives three properties for free:

1. Old binaries and test doubles that never call the setter behave exactly as
   before — the hardcoded 10s is now just the zero-value default.
2. A mixed-version cluster is unaffected; the lease duration is not on the
   wire.
3. The config honesty test that pinned the refusal now pins acceptance, and
   `metadata_ttl` remains the lone refused key in that family, still pointing
   at its tracking issue.

## What Did Not Change

Lease renewal, the coordination election TTL, and the failure-failure lease
hooks all keep their own durations — those are consensus timing, not
destructive-operation guards. If one of them ever needs an operator dial, it
should get its own bounded key and its own retirement ceremony.

The lesson stands from 072, with one addition: the refusal was not shame, it
was a placeholder. Honest `ENOTSUP` made the eventual wiring uneventful — the
key could not gather silent dependents while it did nothing. When it finally
worked, the only behavior that changed was the one the documentation had
promised all along.

## References / Dig deeper

- Specification: `openspec/changes/lease-timeout-wiring-v1/`
- Sibling post: [Configuration That Cannot Lie](/blog/posts/072-configuration-that-cannot-lie/), [Making Refusals Visible](/blog/posts/071-making-refusals-visible/)
- Config and docs: `docs/GUIDES/CONFIGURATION.md` (`[p2p] lease_timeout`), `docs/REFERENCE/P2P.md` (Server Integration), `conf/momo.conf`
- Standards: [docs/CORE/STANDARDS.md](../CORE/STANDARDS.md)
- Code: `src/common/config.go`, `src/transport/s3_communicator.go` (`acquireDeleteLease`), `src/server/daemon_runtime.go` (`configureCluster`)
- Tracking issue: https://github.com/alsotoes/momo/issues/1636

