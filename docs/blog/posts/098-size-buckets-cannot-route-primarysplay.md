---
title: "Size Buckets Cannot Route PrimarySplay — Gate Them Loudly"
date: "2026-12-16T21:37:48Z"
draft: false
post_type: architecture
tags:
  - replication
  - adaptive
  - correctness
  - configuration
categories:
  - metrics
summary: "Size buckets route server-coordinated Chain and Splay uploads by payload size, but client-driven PrimarySplay negotiates its mode before size is known. Instead of a wire change, impossible configurations are rejected at load and mixed configurations log one audit warning when PrimarySplay ignores buckets."
artifacts: [{type: spec, path: openspec/changes/contextual-size-routing-v1}, {type: adr, path: docs/adr/0130-contextual-size-routing-v1.md}, {type: issue, id: "1482"}]
related: ["094-let-every-node-teach-the-order", "095-when-the-order-changes-change-the-mode"]
difficulty: "intermediate"
pattern: "gate-impossible-config"
teaches:
  - "Why an opt-in key that can never take effect is a bug in configuration UX"
  - "How to choose between a protocol change and an explicit load-time gate"
  - "Why mixed-mode runtime cases deserve one bounded audit warning"
---

An operator configured `[replication_order] size_buckets` on a cluster whose
replication order was `3` — PrimarySplay only — and waited for payload-size
routing to kick in. Nothing happened. The logs were clean, the config parsed,
and the buckets were inert. That silent gap is what this change closes.

## The Real Problem

Contextual size routing lets small payloads prefer one server-coordinated
replication mode and large payloads prefer another. The receiving server knows
the object size by the time it chooses between `Chain` and `Splay`, so
`OrderForSize(size)` can select a mode from the bucket matching that size.

Client-driven `PrimarySplay` is different. In that mode the client fans out
replication itself, and it asks the server for the active mode during the
handshake — before it sends file metadata or the payload. The server cannot
apply a size bucket it has not seen yet. When the active mode is `PrimarySplay`,
the buckets simply do nothing.

Two cases are worth separating:

1. **Impossible configuration.** If the global replication order contains no
   server-side mode (`Chain` or `Splay`) — for example PrimarySplay alone or
   `None` alone — then no upload will ever be server-coordinated, and
   `size_buckets` can never have any effect.
2. **Mixed configuration.** The default order `3,2,1` contains PrimarySplay,
   Splay, and Chain. Buckets do apply whenever the negotiated mode is Chain or
   Splay, but an upload that negotiates PrimarySplay still ignores them.

This is not a data-loss or security defect; the key was opt-in and the
consequence was a misleading knob. It is still the kind of configuration lie
that erodes trust in an adaptive system.

## Why the Obvious Solutions Failed

We considered making PrimarySplay honor buckets end to end.

**Handshake size hint.** Extend the handshake so the client declares the upload
size before the server chooses a mode. That would let the server pick a
size-aware mode for every protocol. It also adds a wire field to native
handshakes and requires backward-compatible parsing plus parity across all
transport variants. For a knob that is disabled by default, that is a large
surface with new compatibility obligations.

**Server-published order.** Let the controller publish per-bucket orders to
clients through gossip or a native control message, so the client can select
the mode using its local file size before fan-out. That needs a bounded wire
payload, staleness handling, and a new client decision path. It also moves
adaptive policy into clients, which is a bigger architectural change than the
problem warrants.

**Ignore it and document it.** The existing docs noted the limitation, but a
comment in a reference page does not stop an operator from writing a config
that cannot work. Documentation alone leaves the silent failure in place.

## The Solution

We chose the smallest gate that makes the behavior honest: reject impossible
configurations at load, and warn once at runtime for the mixed case. No wire
format changes, no new protocol behavior, and defaults stay untouched.

### Reject orders that can never use buckets

The config loader already has a concept of server-side fan-out: it is the same
condition that refuses `write_quorum > 1` when no server-coordinated mode can
collect peer acknowledgements. We reuse that predicate. After loading the
optional replication-order section:

```go
// Server-side fan-out is the only path that can consult a size bucket.
// If the configured order has no Chain or Splay mode, buckets can never
// apply: refuse the key instead of accepting a misleading setting.
if config.ReplicationOrder.Enabled && len(config.ReplicationOrder.SizeBuckets) > 0 &&
    !hasServerSideFanout(config.Global.ReplicationOrder) {
    return Configuration{}, fmt.Errorf(
        "'size_buckets' requires a server-side forwarding mode (Chain or Splay) in 'replication_order': %w",
        syscall.EINVAL)
}
```

Two details matter:

- **Enabled and non-empty only.** `mode = off` (the default) and an empty
  `size_buckets` list keep their previous behavior verbatim. Existing
  configurations do not start failing.
- **Mixed orders pass.** The check asks whether *any* server-side mode exists,
  not whether PrimarySplay is absent. The default `3,2,1` order remains valid.

### Warn once when PrimarySplay ignores configured buckets

For a mixed order, some uploads can still route by size and others cannot.
A per-upload warning would spam logs, so the runtime records one bounded
`AUDIT:` line per daemon the first time PrimarySplay is negotiated while
buckets are configured:

```go
// Buckets cannot change client-driven PrimarySplay (mode is negotiated before
// size is known). Keep the mode and warn once per daemon instead of silently
// pretending the buckets applied.
if mode == common.ReplicationPrimarySplay {
    rt.sizeBucketWarnOnce.Do(func() {
        log.Printf("AUDIT: [replication_order] size_buckets ignored for client-driven PrimarySplay uploads (#1482); buckets apply only to Chain/Splay")
    })
    return mode
}
```

Chain and Splay uploads continue through the existing `OrderForSize` lookup,
and no warning is emitted for them.

## The Principle

> **Gate Impossible Configurations at the Trust Boundary**
> A configuration key that can never take effect in the current configuration
> is a lie to the operator. Either make it work everywhere or refuse it at
> load with an actionable error. When it can work for some runtime paths but
> not others, keep the valid configuration and emit one bounded audit warning
> on the unsupported path.
>
> **Applies when**: an opt-in key is inert under a statically impossible
> configuration, the fix would require an invasive protocol or state change,
> and default-disabled behavior must not change.
> **Doesn't apply**: when the configuration is valid and the behavior is simply
> best-effort — don't reject workloads for a partially applicable knob unless
> the operator explicitly opted into the interaction.

## How We Verified

- Configuration tests cover PrimarySplay-only and None-only orders with buckets
  (load fails with `EINVAL` naming `size_buckets`, `Chain`, and `Splay`), mixed
  orders with buckets (load succeeds and retains thresholds), and
  `mode = off` or empty buckets (loading succeeds with no buckets).
- Runtime tests confirm PrimarySplay stays unchanged and emits exactly one
  audit line across repeated uploads, while a large Chain upload still routes
  to Splay without logging the PrimarySplay warning.
- The change adds no transport modifications, so all existing protocol and
  client/server compatibility tests continue to exercise the same wire format.
- The common, server, metrics, and replication-order packages pass under the
  race detector; `go build`, `go vet`, and `gofmt` are clean.

## What Could Go Wrong (Failure Modes)

- **Existing bad configs start failing at startup.** A deployment that runs
  PrimarySplay-only with `size_buckets` set will now fail to load. That is the
  intended outcome: the key was doing nothing before, and the error tells the
  operator to remove `size_buckets` or add a Chain/Splay mode.
- **The warning fires once per daemon, not once per request or per cluster.**
  A long-lived daemon that never negotiates PrimarySplay emits no warning. A
  fleet where only one node sees PrimarySplay logs one line there.
- **Mixed-looking orders can still be impossible in practice.** The gate checks
  static `[global] replication_order`. A client that never negotiates Chain or
  Splay still will not benefit from buckets; the audit line is the operational
  signal for that.
- **No compatibility smoke test for a wire hint exists** because no wire
  change was made. That keeps the blast radius small, but it also means the
  underlying PrimarySplay limitation remains documented rather than solved.

## When NOT to Use This (Boundaries)

Do not add a load-time gate for every opt-in optimization that happens not to
apply to every mode. Gate only when the key is provably inert for the configured
mode set and the error is cheap for an operator to act on. If a future change
adds a handshake size hint or a bounded server-published bucket order, this gate
can be relaxed for the supported protocols, but the mixed-mode audit warning
should remain until PrimarySplay genuinely uses buckets.

## References / Dig deeper

- Specification: `openspec/changes/contextual-size-routing-v1/`
- Architecture decision: `docs/adr/0130-contextual-size-routing-v1.md`
- Sibling posts: [Let Every Node Teach the Order](/blog/posts/094-let-every-node-teach-the-order/), [When the Order Changes, Change the Mode](/blog/posts/095-when-the-order-changes-change-the-mode/)
- Configuration reference: `docs/GUIDES/CONFIGURATION.md`, `conf/momo.conf`
- Replication-order caveats: `docs/REFERENCE/REPLICATION_ORDER.md`
- Code: `src/common/config.go`, `src/server/daemon_runtime.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1482
