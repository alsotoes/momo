# 0067-adaptive-knobs-foundation

## Status
Accepted

## Confidence
High

## Context
Adaptive math is duplicated. `metrics/adaptive.go` had its own EWMA learner,
and `p2p/metadata_rpc.go`, `server/payload_pool.go`, and `client/pheromone.go`
each carry a separate smoothing scheme. Every new adaptive knob would add a
fifth copy of the same clamp-and-smooth code, with its own bugs.

The pragmatic first step is not a grand contract: it is removing the duplicate
that already has tests and callers, so later migrations have one known-good
learner to target.

## Decision
- Shared Learner: The repository exposes a concurrency-safe EWMA learner in `src/common/adaptive` that tracks mean, variance, and sample count.
- Input Safety: Non-finite samples are ignored and an out-of-range alpha falls back to the default 0.2.
- No Behavior Change: Migrating `metrics.EWMALearner` onto the shared type keeps the existing metrics API and tests passing unmodified.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: 

## References
- Issue: #1404
- PR: #1405
- Spec: `openspec/changes/adaptive-knobs-foundation/`
- Blog: 

