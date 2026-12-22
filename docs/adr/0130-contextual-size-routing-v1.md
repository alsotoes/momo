# 0130-contextual-size-routing-v1

## Status
Accepted

## Confidence
High

## Context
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

## Decision
- Reject impossible size-bucket configurations at load: When `[replication_order]` is enabled with a non-empty `size_buckets` list, the configuration loader SHALL require at least one server-side forwarding mode (`Chain` or `Splay`) in `[global] replication_order`. If none exists (for example PrimarySplay-only or None-only orders), loading SHALL fail with an error wrapping `syscall.EINVAL` that names `size_buckets` and the required modes.
- Runtime audit warning for ignored PrimarySplay buckets: When contextual routing is enabled with non-empty `size_buckets` and the negotiated upload mode is `PrimarySplay`, `contextualMode` SHALL return the mode unchanged (client-driven fan-out is not rewritten) and SHALL emit one bounded `AUDIT:` log line per daemon noting that size buckets apply only to server-coordinated `Chain`/`Splay` uploads. Repeated PrimarySplay uploads SHALL NOT repeat the log line.
- No wire or protocol change: The gate SHALL NOT modify handshake framing or any transport behavior; all protocols (momo-tcp, momo-quic, s3-tcp, s3-quic) keep existing behavior.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Planned
- **Blog post**: docs/blog/posts/098-size-buckets-cannot-route-primarysplay.md

## References
- Issue: #1482
- PR: #1493
- Spec: `openspec/changes/contextual-size-routing-v1/`
- Blog: docs/blog/posts/098-size-buckets-cannot-route-primarysplay.md

