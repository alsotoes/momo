# Adaptive Knobs Foundation

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1404

## Purpose

Provide one shared EWMA learner so Momo's adaptive components stop duplicating
smoothing math, without changing any observable behavior.

## Requirements

### Requirement: Shared Learner

The repository exposes a concurrency-safe EWMA learner in `src/common/adaptive`
that tracks mean, variance, and sample count.

#### Scenario: Learning a stream
**Given** a learner with alpha 0.5
**When** it observes 10 then 20
**Then** its mean is 15 and its sample count is 2

### Requirement: Input Safety

Non-finite samples are ignored and an out-of-range alpha falls back to the
default 0.2.

#### Scenario: NaN and Inf
**Given** a fresh learner
**When** NaN and both infinities are added
**Then** the sample count stays zero

### Requirement: No Behavior Change

Migrating `metrics.EWMALearner` onto the shared type keeps the existing metrics
API and tests passing unmodified.

#### Scenario: Existing consumer
**Given** the metrics adaptive tests
**When** the learner is aliased to the shared package
**Then** every existing test still passes
