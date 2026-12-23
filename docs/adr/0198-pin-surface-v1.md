# 0198-pin-surface-v1

## Status
Accepted

## Confidence
High

## Context
GC pins (#1464) were storage-internal: no HTTP surface, no policy, no
telemetry, so `LESSONS_LEARNED` item 18 stayed partial.

## Decision
- S3 pin subresource: The gateway SHALL expose `PUT`, `GET` and `DELETE` on `/{bucket}/{key}?pin`: PUT pins the object's current hash with optional reason and RFC3339 expiry, GET returns the active pin record, DELETE releases it. Missing key SHALL answer 404 `NoSuchKey`; an unpinned GET SHALL answer 404 `NoSuchPin`; a store without the pin capability SHALL answer 501.
- Auto-pin policy: `[pins] auto_pin_prefixes` SHALL pin every new write whose name starts with a listed prefix after the write succeeds (identity `policy:auto-pin`), honoring `auto_pin_expiry_days` (0 = no expiry). Invalid prefixes or expiry SHALL fail config load with EINVAL.
- Pin telemetry: The metrics endpoint SHALL expose `momo_pins_active` and `/health/detailed` SHALL include a `pins` block with the active count when the storage provider supports PinStats.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/115-pins-you-can-reach.md

## References
- Issue: #1577
- PR: #1682
- Spec: `openspec/changes/pin-surface-v1/`
- Blog: docs/blog/posts/115-pins-you-can-reach.md

