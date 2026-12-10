# Tasks — Adaptive Knobs Foundation

## Code
- [x] Add `src/common/adaptive/learner.go`: EWMA mean/variance/sample count,
  alpha validation, non-finite rejection, mutex-guarded.
- [x] Alias `metrics.EWMALearner` to the shared type and delegate
  `NewEWMALearner`; no call-site changes.

## Tests
- [x] Learner tests (written first): mean tracking, invalid alpha fallback,
  NaN/Inf rejection, stddev, 100-goroutine concurrency under `-race`.
- [x] Existing metrics adaptive tests pass unmodified.

## Docs
- [x] ADR synced (`make adr-sync`).
- [x] `no-blog` justification (internal refactor, no user-facing surface).
