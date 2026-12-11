---
title: "The Knobs You Cannot Turn"
date: "2026-12-11T04:25:31Z"
draft: false
post_type: architecture
tags:
  - bolt
  - sentinel
  - configuration
  - rebalance
  - homeostasis
categories:
  - performance
summary: "The rebalance loop decided a peer was saturated at exactly 95% disk and 1000 in-flight requests, and sampled admission pressure every ten seconds. Correct defaults, terrible laws. The fix is not smarter constants — it is making them configurable without changing what an old config does."
artifacts:
  - {type: spec, path: openspec/changes/unfreeze-config-v1}
  - {type: adr, path: docs/adr/0118-unfreeze-config-v1.md}
  - {type: issue, id: "1406"}
related: ["079-daemon-runtime-decomposition", "081-capacity-is-not-a-constant"]
difficulty: "intermediate"
pattern: "config-with-defaults"
teaches:
  - "Why a correct constant is still a limit"
  - "How to add a config key without changing old behavior"
  - "How to keep scheduling bounds testable without package globals"
---

A peer was saturated, the rebalance loop decided, at exactly 95% disk or 1000
in-flight requests. Admission sampled host pressure every ten seconds. Nothing
was wrong with those numbers. On a small cluster they were right. On a large,
slow, or heterogeneous one they were simply not the operator's numbers, and the
only way to change them was to rebuild the daemon.

That is the quiet cost of a hardcoded value: it is not a decision, it is a law.
Defaults are where a knob starts, not where it ends.

## The obvious non-fixes

Lowering or raising the constant in source does not help. The next deployment
needs a different number, and now every operator runs a fork.

Reading the value from an environment variable per call adds a lookup to the
hot path and hides the setting from the config file operators already use.

Inventing an "adaptive threshold" for peer saturation is worse: the loop would
now react to its own sheds. A destination that just received traffic reports
more in-flight requests, looks saturated, and the next shed avoids it. Feedback,
not adaptation.

## The shape that works

Three rules, applied to every new key:

1. **Default equals the old constant.** An existing `momo.conf` behaves
   identically. The change is invisible until someone opts in.
2. **Validate at load, not at use.** A zero scan cap would silently make the
   domain pass a no-op forever; refusing it with `EINVAL` at startup is the
   🛡 Sentinel choice.
3. **Copy bounds into the runner.** Tests shrink the budget to 150 ms by
   setting a field on the runner, not by mutating a package variable that
   production goroutines also read.

The config surface stayed small and honest:

```ini
[server]
homeostasis_interval = 10        ; admission pressure sampling, seconds

[rebalance]
peer_disk_saturated = 95         ; destination avoidance, percent
peer_inflight_saturated = 1000   ; destination avoidance, requests
domain_probe_scan_cap = 64       ; blobs probed per failure-domain pass
domain_probe_concurrency = 8     ; in-flight presence probes
domain_cycle_budget_seconds = 10 ; wall-clock bound for one pass
```

## Why not everything at once

`MaxFileSize` and the network dial/idle timeouts look like the same problem and
are not. The 1 GiB cap is enforced in storage, transport, the client, and FUSE;
configuring one layer without the others lets the server accept an object the
backend then rejects. Those limits move together or not at all, so they get
their own change. The principle here is the ⚡ Bolt one applied to config: do not
put a value in two places and call it agreement.

## Verification

- Table tests prove defaults, overrides, and rejection of zero/out-of-range
  values.
- A unit test drives `peerLoadTier` with relaxed thresholds to prove the cutoff
  is read, not baked in.
- The failure-domain budget test now sets the runner field, so it no longer
  mutates process state and still finishes in ~150 ms.
- Full suite, `-race`, and lint stay green; the defaults mean no E2E behaviour
  changes.

## Failure modes

- **Config drift**: two keys for the same concept (peer saturation vs disk
  water marks) will confuse operators. Document the distinction: water marks
  govern *this* node shedding; saturation governs *where* it sheds.
- **Tuning too aggressively**: a low in-flight saturation avoids healthy peers
  and stalls shedding. Keep the floor validation, and prefer defaults until
  measurements justify a change.

## References / Dig deeper

- Spec: `openspec/changes/unfreeze-config-v1/`
- ADR: `docs/adr/0118-unfreeze-config-v1.md`
- Issue: [#1406](https://github.com/alsotoes/momo/issues/1406)
- Umbrella: [#1403](https://github.com/alsotoes/momo/issues/1403)
- Code: `src/server/rebalance.go`, `src/server/deadlines.go`, `src/common/config.go`
- Standards: `docs/CORE/STANDARDS.md`
