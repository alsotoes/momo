# Change: Adaptive Knobs Foundation

**PR:** https://github.com/alsotoes/momo/pull/1405

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1404
- https://github.com/alsotoes/momo/issues/1403 (umbrella: adaptive systems maturity)

## Why

Adaptive math is duplicated. `metrics/adaptive.go` had its own EWMA learner,
and `p2p/metadata_rpc.go`, `server/payload_pool.go`, and `client/pheromone.go`
each carry a separate smoothing scheme. Every new adaptive knob would add a
fifth copy of the same clamp-and-smooth code, with its own bugs.

The pragmatic first step is not a grand contract: it is removing the duplicate
that already has tests and callers, so later migrations have one known-good
learner to target.

## What Changes

- New `src/common/adaptive` package with the EWMA learner (mean, variance,
  sample count, alpha validation, non-finite rejection, concurrency-safe).
- `metrics.EWMALearner` becomes an alias over it; `metrics.NewEWMALearner`
  delegates. No call site changes.

## Non-Goals

- No config keys, no behavior change, no new consumers.
- Policy stays with callers: clamps, hysteresis, dwell, and persistence remain
  in `AdaptiveThresholds` for now.
- The metadata-timeout, payload-pool, and pheromone learners migrate in
  follow-ups, each preserving its own sample gates and persistence.
