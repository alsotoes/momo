---
title: "Admission Does Not Know Your Hardware"
date: "2026-12-11T16:17:20Z"
draft: false
post_type: architecture
tags:
  - configuration
  - server
  - adaptive
categories:
  - origin
summary: "The connection-admission controller cut capacity in half at 80% CPU and to a quarter at 90%. Those numbers are a guess about your hardware. They are now configuration, with the old behavior as the default."
artifacts:
  - {type: spec, path: openspec/changes/homeostasis-thresholds-v1}
  - {type: adr, path: docs/adr/0119-homeostasis-thresholds-v1.md}
  - {type: issue, id: "1417"}
related: ["083-one-limit-everywhere", "085-a-deadline-that-scales-with-the-object"]
difficulty: "intermediate"
pattern: "config-with-defaults"
teaches:
  - "Why load-shedding watermarks are deployment policy, not constants"
  - "How to thread thresholds into an admission controller without a global"
  - "Why defaults must reproduce the previous policy exactly"
---

A dedicated NVMe server can sit at 85% CPU all day; that is what it is
for. A small shared VM at 85% memory is minutes from the OOM killer.
The admission controller used the same numbers for both: above 80% CPU or
memory, halve the connection limit; above 90%, cut it to a quarter.

## Policy belongs in configuration

The sampling loop already had an interval key. The watermarks and the
resulting limits were constants inside `UpdateMetrics`. Four keys close the
gap:

```ini
[server]
homeostasis_moderate_water = 80   # percent CPU or memory
homeostasis_critical_water = 90
homeostasis_moderate_limit = 50   # percent of probed capacity
homeostasis_critical_limit = 25
```

The controller receives them as a small struct. Its constructor keeps a
defensive fallback so a hand-built `common.Configuration` in a test or an
older config still means 80/90 → 50%/25%.

## Ordering is the safety check

An inverted pair is a configuration bug that would silently invert the
controller's behavior: shed before normal load, or barely shed at all. The
loader refuses:

- `0 < moderate_water < critical_water <= 100`
- `0 < critical_limit <= moderate_limit <= 100`

Invalid combinations fail at startup with EINVAL instead of producing a
plausible but wrong policy.

## What this does not change

The controller still samples on the configured interval, still uses the
environment-probed capacity as 100%, and still promotes back to full capacity
as soon as pressure drops below the moderate mark. This change unfreezes the
policy; it does not add hysteresis or change the step size. Damping is a
separate decision with its own trade-offs.

## Verification

- Config tests pin defaults, overrides, and each rejected combination.
- Controller tests exercise default behavior, custom thresholds, recovery, and
  the invalid-input fallback.
- The full suite and lint stay green because the defaults are unchanged.

## Failure modes

- **Setting the watermarks too high** delays shedding until the host is already
  thrashing. Keep the critical mark below the point where the kernel starts
  reclaiming aggressively.
- **Setting the limits too low** turns a brief spike into a capacity collapse.
  The limit is a percentage of probed capacity, not an absolute connection
  count.
- **Tuning per node, not per fleet** recreates the original problem in reverse:
  a mixed fleet inherits mixed admission behavior. Keep the values in shared
  configuration unless a node genuinely differs.

## References / Dig deeper

- Spec: `openspec/changes/homeostasis-thresholds-v1/`
- ADR: `docs/adr/0119-homeostasis-thresholds-v1.md`
- Issue: [#1417](https://github.com/alsotoes/momo/issues/1417)
- Umbrella: [#1403](https://github.com/alsotoes/momo/issues/1403)
- Code: `src/server/concurrency.go`, `src/common/config.go`
- Comparable policy knobs: Kubernetes kubelet eviction thresholds, Envoy
  overload-manager resource thresholds
