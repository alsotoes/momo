---
title: "Cleanup Should Follow Its Own Policy"
date: "2026-12-11T23:04:45Z"
draft: false
post_type: architecture
tags:
  - configuration
  - storage
  - audit
categories:
  - storage
summary: "Two background sweeps enforced a retention window they ignored: audit pruning ran daily regardless of the retention setting, and multipart reaping ran every ten minutes regardless of the upload TTL. Both now derive their cadence from the policy they enforce, with unchanged defaults."
artifacts:
  - {type: spec, path: openspec/changes/housekeeping-cadence-v1}
  - {type: adr, path: docs/adr/0122-housekeeping-cadence-v1.md}
  - {type: issue, id: "1423"}
related: ["086-gossip-needs-its-own-timeouts", "088-fuse-writes-should-not-fit-in-ram"]
difficulty: "beginner"
pattern: "derive-from-policy"
teaches:
  - "Why a sweep interval is the granularity of a retention policy"
  - "How to derive cadence without adding configuration keys"
  - "Why floors and ceilings still matter for derived values"
---

Retention was configurable. The sweeper was not. An audit log with a one-day
retention still waited up to a day for its next prune, and an S3 multipart
upload with a one-minute TTL could keep its parts for ten.

The interval is not a separate policy; it is the granularity of the policy that
already exists.

## Twice per window, bounded

```
audit prune   = retention / 2, clamped to [10 min, 24 h]
multipart reap = ttl / 2,       clamped to [ 1 min, 10 min]
```

Default configurations do not move: 365-day audit retention stays at the
historical 24-hour sweep, and the 24-hour multipart TTL stays at ten minutes.
A one-day retention prunes every twelve hours; a five-minute TTL reaps every
two and a half.

The clamps matter. Without the floor, a one-minute TTL becomes a thirty-second
sweep, then a busy loop as operators shorten it further. Without the ceiling, a
year-long retention turns a cheap daily scan into an hourly one for no benefit.

## Same precedent, different systems

Redis' active-expire cycle scales its effort with the keys that carry a TTL.
Kubernetes garbage collection and systemd timers tie cadence to the configured
lifetime rather than a constant. Expensive cleanup is only justified at the
rate the policy demands.

## Why not a new key

Two more configuration keys would let an operator set a sweep faster than the
retention it enforces, or slower, recreating the same mismatch with more
surface. Deriving the cadence keeps one source of truth. If a deployment ever
needs a different granularity, that is a new policy decision, not a missing
dial.

## Verification

- Unit tests pin the default caps, the half-window values, and both floors.
- The loop and reaper still run once at startup, so a long-down node catches up
  immediately.
- The full suite stays green because default cadences are unchanged.

## Failure modes

- **Very short windows** make the floor the dominant cadence. That is
  intentional: cleanup cost must stay bounded even when retention is tiny.
- **A retention of zero or less** disables the audit loop before the interval is
  computed; the helper is defensive but the disabled path is authoritative.
- **Assuming the sweep is exact** can mislead: entries can outlive the window by
  up to one interval. Half the window bounds that lag.

## References / Dig deeper

- Spec: `openspec/changes/housekeeping-cadence-v1/`
- ADR: `docs/adr/0122-housekeeping-cadence-v1.md`
- Issue: [#1423](https://github.com/alsotoes/momo/issues/1423)
- Inventory: `docs/REFERENCE/ADAPTIVE_GAPS.md`
- Code: `src/server/audit_retention.go`, `src/transport/s3_multipart_reaper.go`
