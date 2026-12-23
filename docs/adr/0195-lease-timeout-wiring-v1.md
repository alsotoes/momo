# 0195-lease-timeout-wiring-v1

## Status
Accepted

## Confidence
High

## Context
`[p2p] lease_timeout` was documented but refused at load with `ENOTSUP` (#1323)
because no caller consumed it; the S3 delete lease hardcoded 10s. The key looked
supported but could not be set.

## Decision
- lease_timeout config: `[p2p] lease_timeout` SHALL be accepted with valid range 1..3600 seconds and default 10 when unset; values outside the range SHALL fail config load with `EINVAL` naming the key.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/112-lease-timeout-tells-the-truth.md

## References
- Issue: #1636
- PR: #1679
- Spec: `openspec/changes/lease-timeout-wiring-v1/`
- Blog: docs/blog/posts/112-lease-timeout-tells-the-truth.md

