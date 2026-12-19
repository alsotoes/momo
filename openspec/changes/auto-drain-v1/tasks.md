# Tasks: Hysteresis-Based Automatic Self-Drain

- [x] `[auto_drain]` config parsing/validation
- [x] Atomic `Node.Drained` placement exclusion + thread-safe gossip `MsgDrain`
- [x] Bounded sampler, hysteresis, cooldown, invalid-telemetry reset, abort path
- [x] Bounded migration passes with timeout; read serving during drain; write rejection while draining
- [x] Health `auto_drain` block + `momo_auto_drain_*` metrics
- [x] Tests: config, hysteresis/reset/invalid, failure abort/cooldown, metrics/health/placement, drain wire validation
- [x] Docs: CONFIGURATION, ARCHITECTURE, ADAPTIVE_SYSTEMS/ADAPTIVE_GAPS, conf/momo.conf
- [x] ADR via `make adr-sync`, blog post with bidirectional related links, validators
- [x] PR/merge/master checks
