---
title: "Timeouts Are Not Universal"
date: "2026-12-11T05:40:13Z"
draft: false
post_type: architecture
tags:
  - bolt
  - sentinel
  - configuration
  - transport
categories:
  - transport
summary: "Inbound deadlines were configurable; outbound dials still gave up after ten seconds and dropped silent links after thirty. The same cluster across a WAN and across a rack needs different numbers. A hardcoded timeout is a deployment assumption wearing a constant's clothes."
artifacts:
  - {type: spec, path: openspec/changes/configurable-outbound-timeouts}
  - {type: adr, path: docs/adr/0112-configurable-outbound-timeouts.md}
  - {type: issue, id: "1411"}
related: ["081-capacity-is-not-a-constant", "083-one-limit-everywhere"]
difficulty: "intermediate"
pattern: "config-with-defaults"
teaches:
  - "Why inbound and outbound timeouts should be configurable together"
  - "How to thread a timeout through dial paths without a global"
  - "Why defaults must stay identical for existing configs"
---

The handshake had a configurable deadline. The metadata phase had a
configurable deadline. The outbound dial to a peer had ten seconds, written in
`common/net.go`, and every outbound connection got a thirty-second idle
timeout, also written there.

The asymmetry only bites in the field. A cluster spanning regions needs a dial
that tolerates 200 ms RTT; ten seconds is generous until it is not, and when it
is not the failure looks like "peer unreachable" rather than "tune the dial". A
rack-local cluster wants failures to surface fast; thirty seconds of silence is
an eternity when a peer died. Same binary, opposite needs.

## Thread the value, do not store it globally

The tempting shortcut is a package-level variable set at startup. It saves a
parameter and creates a hidden dependency every networking test has to know
about. The 🛡 Sentinel choice is explicit:

```go
func DialSocketWithContextAndTimeouts(ctx context.Context, addr string,
    dialTimeout, idleTimeout time.Duration) (net.Conn, error)
```

`Configuration` resolves the policy once:

```go
func (c Configuration) DialTimeout() time.Duration {
    if c.Server.DialTimeoutSeconds > 0 {
        return time.Duration(c.Server.DialTimeoutSeconds) * time.Second
    }
    return DefaultDialTimeout
}
```

Then the protocol factory and the metrics replication broadcast pass their
values. The legacy `DialSocket` keeps the defaults, so code without a config
still works.

## Defaults are the contract

Absent keys mean ten seconds and thirty seconds — the exact old behavior. An
existing `momo.conf` cannot regress because it says nothing about timeouts.
Zero is refused at load because a zero dialer means "fail immediately", never
"use the default".

## Verification

- Config tests pin defaults, overrides, and rejection of zero.
- A listener that accepts and then stays silent proves the idle wrapper fires
  through the new helper, in about the configured hundred milliseconds rather
  than the thirty-second default.
- The full suite stays green because the defaults are unchanged.

## Failure modes

- **Very small idle timeouts** can abort legitimate slow streams. Keep it above
  the slowest expected quiet period; this is a ⚡ Bolt trade against detection
  speed.
- **Very large dial timeouts** delay failover. Pair a generous dial with a
  short suspicion timeout in gossip so the cluster notices a dead peer before
  the dial gives up.

## References / Dig deeper

- Spec: `openspec/changes/configurable-outbound-timeouts/`
- ADR: `docs/adr/0112-configurable-outbound-timeouts.md`
- Issue: [#1411](https://github.com/alsotoes/momo/issues/1411)
- Umbrella: [#1403](https://github.com/alsotoes/momo/issues/1403)
- Code: `src/common/net.go`, `src/transport/factory.go`, `src/common/config.go`
- Standards: `docs/CORE/STANDARDS.md`
