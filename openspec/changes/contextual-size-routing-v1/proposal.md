---
github_issue_id: 1482
github_issue_url: https://github.com/alsotoes/momo/issues/1482
github_issue_title: "feat(replication_order): make size-bucket routing apply to client-driven PrimarySplay"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, go, automation, triage, design, severity:low]
github_pr_id:
---
# Change: Contextual Size-Bucket Routing Gate

**PR:** https://github.com/alsotoes/momo/pull/1493

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1482 (tracking)
- https://github.com/alsotoes/momo/issues/1480 (runtime fixes)
- https://github.com/alsotoes/momo/issues/1475 (size buckets)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems umbrella)

## Why

`[replication_order] size_buckets` routes server-coordinated `Chain`/`Splay`
uploads with `OrderForSize(meta.Size)`, but a client-driven `PrimarySplay`
upload negotiates its mode in the handshake before metadata and payload size
are known. Consequences:

- A configuration whose static `replication_order` contains only client-side
  modes (for example `replication_order = 3`) can never apply `size_buckets`,
  yet the key loads silently and operators believe routing is active.
- In mixed orders (the default `3,2,1` includes PrimarySplay first), the active
  mode can be PrimarySplay and buckets are silently inert for those uploads.

Options considered:

1. **Handshake size hint** — requires a wire change and protocol parity across
   momo-tcp, momo-quic, s3-tcp and s3-quic, plus backward-compatible handling.
   Too invasive for a silently inert opt-in key.
2. **Server-published order** — requires bounded gossip/native control payloads,
   staleness handling, and client-side mode selection before fan-out. Larger
   surface with new coordination semantics.
3. **Explicit gate** — refuse impossible configurations at load and audit-log
   the ignored PrimarySplay case at runtime. Default-preserving, no wire
   change, no protocol parity risk.

This change takes option 3: the configured-visibility rule from #1323
("configuration keys must either change behaviour or be refused at load")
applied to contextual size buckets.

## What Changes

- `src/common/config.go`: after loading `[replication_order]`, reject
  `size_buckets` with `EINVAL` when `[global] replication_order` contains no
  server-side forwarding mode (`Chain` or `Splay`). Mixed orders stay valid;
  `enabled=false` and empty buckets are unchanged.
- `src/server/daemon_runtime.go`: when contextual routing is active and a
  PrimarySplay upload is negotiated, keep the mode unchanged and emit one
  bounded `AUDIT:` log line per daemon explaining buckets apply only to
  Chain/Splay.
- Tests: config rejection/allowance/defaults and runtime mixed-mode behavior.
- Docs: CONFIGURATION.md, REFERENCE/REPLICATION_ORDER.md,
  REFERENCE/REPLICATION_STRATEGIES.md, REFERENCE/POLYMORPHIC_SYSTEM.md,
  REFERENCE/ADAPTIVE_GAPS.md, ARCHITECTURE.md, conf/momo.conf.
- ADR (auto-synced) and blog post per Rules 76-78.

## Non-Goals

- No handshake/wire change and no new protocol parity surface.
- No change to `OrderForSize` ranking or tracker behavior.
- No change to `PrimarySplay` client fan-out.

## Impact

Default behavior unchanged (`enabled=false` or no `size_buckets`). Operators
with PrimarySplay-only orders and configured buckets now fail fast with an
explicit EINVAL; mixed-mode operators see an explicit audit warning on first
PrimarySplay upload.
