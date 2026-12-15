---
title: "Gossip Needs Its Own Timeouts"
date: "2026-12-11T22:44:02Z"
draft: false
post_type: architecture
tags:
  - configuration
  - p2p
  - transport
categories:
  - p2p
summary: "The P2P transport gave every gossip, metadata, lease and presence RPC the same hardcoded deadlines: five seconds to write, thirty to read. WAN clusters need more; fast clusters want less. Both are now configuration, and QUIC finally shares the configured dial timeout."
artifacts:
  - {type: spec, path: openspec/changes/p2p-timeouts-v1}
  - {type: adr, path: docs/adr/0124-p2p-timeouts-v1.md}
  - {type: issue, id: "1421"}
related: ["085-a-deadline-that-scales-with-the-object", "087-cleanup-should-follow-its-own-policy", "089-native-deadlines-that-respect-progress", "090-http-headers-and-quic-accepts-need-bounds"]
difficulty: "intermediate"
pattern: "config-with-defaults"
teaches:
  - "Why control-plane RPC deadlines differ from data-plane timeouts"
  - "How to thread transport deadlines without a package global"
  - "Why a dial timeout must be shared across protocols"
---

The data connection had tunable dial and idle deadlines. The P2P control
transport did not: every write to a peer got five seconds, every read of the
next RPC thirty. Those numbers are fine for a rack and hostile to a
cross-region link, where a busy metadata frame can take longer than five
seconds to flush.

## Two deadlines, two meanings

- `write_timeout` bounds writing one RPC frame. It protects against a peer that
  accepts the connection but stops reading.
- `read_timeout` bounds waiting for the next RPC. A silent peer trips it and is
  dropped from the transport.

They are separate on purpose. Raising the write timeout for a slow link does
not make a dead peer linger on reads; lowering the read timeout for fast
failure detection does not abort legitimate writes.

```ini
[p2p]
write_timeout = 5    # seconds, one RPC frame
read_timeout = 30    # seconds, next RPC
```

Absent keys keep the old behavior. Invalid values fail at load instead of
silently becoming a default that looks configured.

## The dial timeout is not a P2P detail

The QUIC data dial had its own fixed ten seconds while TCP dials already
followed `[server] dial_timeout`. Two protocols in the same client, two
policies. The QUIC path now uses the configured dial timeout, so an operator
who raises it for a WAN sees the change on both transports.

## What stays fixed

Gossip intervals, suspicion timeout, fanout, and ping behavior are untouched.
This change moves transport deadlines only; SWIM policy is a separate concern
and a later runtime-reconfiguration step.

## Verification

- Config tests pin defaults, overrides, and rejection of zero or negative
  values.
- Transport tests pin the default and configured deadline helpers.
- The full suite stays green because absent keys behave exactly as before.

## Failure modes

- **Lowering the read timeout too far** drops healthy but busy peers, causing
  membership churn and unnecessary lease movement. Keep it above the slowest
  expected RPC gap.
- **Raising the write timeout without a matching read timeout** lets a
  half-open peer hold a writer while the reader side still gives up quickly;
  tune them together for the link.
- **Per-node divergence** creates asymmetric timeouts across a fleet. Keep the
  values in shared configuration unless a node genuinely sits on a different
  network path.

## References / Dig deeper

- Spec: `openspec/changes/p2p-timeouts-v1/`
- ADR: `docs/adr/0124-p2p-timeouts-v1.md`
- Issue: [#1421](https://github.com/alsotoes/momo/issues/1421)
- Umbrella: [#1403](https://github.com/alsotoes/momo/issues/1403)
- Code: `src/p2p/tcp_transport.go`, `src/transport/factory.go`
