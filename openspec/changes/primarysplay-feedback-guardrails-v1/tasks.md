# Tasks — Trusted PrimarySplay Feedback, Warn Mode, Guardrails

## Code
- [x] Add common `UploadFeedback` validation and native `ModeReplicationFeedback`.
- [x] Add transport feedback sink/handler and TCP/QUIC `SendUploadFeedback`.
- [x] Client reports PrimarySplay end-to-end feedback for trusted native clients under data_path policy.
- [x] Add `[replication_order] mode` (off/warn/auto/observe_only), legacy enabled mapping.
- [x] Add `min_score_delta`, `max_order_changes`, `order_change_window_seconds`, `sample_every_n` with validation and defaults.
- [x] Implement reorder hysteresis and circuit breaker; warn mode keeps live order.
- [x] Export active mode/rank, switch/reorder counters, per-mode component gauges.

## Tests
- [x] Config defaults/overrides/invalid values and legacy enabled mapping.
- [x] Reorder hysteresis and circuit breaker tests.
- [x] Feedback validation, transport handler, server sink, external refusal, client helper tests.
- [x] Sampling every-N test; warn-mode no-mutation test; metrics gauge tests.
- [x] `-race` on touched packages and full suite.

## Docs
- [x] Update CONFIGURATION.md, conf/momo.conf, ARCHITECTURE.md, POLYMORPHIC_SYSTEM.md, ADAPTIVE_GAPS.md.
- [x] ADR synced and blog post per Rule 76.
