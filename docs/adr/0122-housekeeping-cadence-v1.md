# 0122-housekeeping-cadence-v1

## Status
Accepted

## Confidence
High

## Context
Two sweeps enforced a policy but ignored its configured window:

- Audit pruning ran every 24 h regardless of `[audit] retention_days`.
- S3 multipart reaping ran every 10 min regardless of `multipart_upload_ttl`.

A one-day audit retention could exceed its window by nearly a day; a one-minute
multipart TTL could leave parts for ten. The interval is the granularity of the
policy, so it should derive from it.

## Decision
- Audit Cadence: The audit prune loop SHALL run twice per retention window, clamped to [10 minutes, 24 hours].
- Multipart Cadence: The multipart reaper SHALL sweep twice per upload TTL, clamped to [1 minute, 10 minutes].
- Bounded Cost: Neither cadence SHALL fall below its floor or rise above its cap, so short windows do not create a busy loop and long windows do not delay cleanup unboundedly.
- Documentation Inventory: The repository SHALL document implemented and remaining adaptive gaps.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/087-cleanup-should-follow-its-own-policy.md

## References
- Issue: #1423
- PR: #1424
- Spec: `openspec/changes/housekeeping-cadence-v1/`
- Blog: docs/blog/posts/087-cleanup-should-follow-its-own-policy.md

