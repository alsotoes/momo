# 0118-unfreeze-config-v1

## Status
Accepted

## Confidence
High

## Context
Operational values were baked into source: the admission controller sampled
pressure every 10 s, and the rebalance loop treated a peer as saturated at a
fixed 95% disk / 1000 in-flight, probed at most 64 blobs with 8 probes and a
10 s budget. Changing any of them required a rebuild, and a large or slow
cluster could not tune the pass at all.

## Decision
- Configurable Scheduling Bounds: The admission interval and the rebalance saturation thresholds, scan cap, probe concurrency, and pass budget are read from configuration.
- Defaults Preserve Behavior: Absent keys keep the previous constants, so an existing config behaves exactly as before.
- Invalid Values Are Refused: Out-of-range values fail at load with an explicit error naming the key.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/080-the-knobs-you-cannot-turn.md

## References
- Issue: #1406
- PR: #1407
- Spec: `openspec/changes/unfreeze-config-v1/`
- Blog: docs/blog/posts/080-the-knobs-you-cannot-turn.md

