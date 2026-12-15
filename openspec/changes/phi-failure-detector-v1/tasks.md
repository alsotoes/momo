# Tasks — Phi-Accrual Failure Detection

## Code
- [ ] Add phi-accrual estimator with bounded per-peer sample window and validation.
- [ ] Integrate score as an opt-in/bounded input to SWIM suspicion and health/drain signals with hysteresis and minimum samples.
- [ ] Add config keys with defaults preserving current behavior; validate bounds/refuse invalid values.
- [ ] Add metrics/health fields for phi samples, threshold crossings, and decisions without hot-path allocations.

## Tests
- [ ] Table-driven phi math tests: steady, jitter, loss, silent peer, minimum samples, bounds.
- [ ] Simulated cluster latency/jitter/loss benchmark comparing detection latency and false positives vs current detector.
- [ ] Mixed-version compatibility test; disabled path unchanged; `-race`, `goleak.VerifyNone(t)`, ephemeral ports (Rule 40).

## Docs
- [ ] Update `docs/REFERENCE/P2P.md`, `docs/ARCHITECTURE.md`, `docs/GUIDES/CONFIGURATION.md`, `conf/momo.conf`, `docs/REFERENCE/ADAPTIVE_GAPS.md`.
- [ ] ADR synced (`make adr-sync`).
- [ ] Blog post per Rule 76.
- [ ] `make blog-check` and `make adr-sync-check`.
