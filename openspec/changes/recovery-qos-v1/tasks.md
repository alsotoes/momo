# Tasks: Unified Background I/O QoS

- [x] `[recovery_qos]` config parsing/validation
- [x] `storage.RecoveryQoS` token buckets, concurrency semaphore, pause hysteresis, stats
- [x] Scrub/rebuild Wait+Acquire integration; foreground observation from load sampler
- [x] Metrics `momo_recovery_qos_*` + optional `recovery_qos` health block
- [x] Tests: config defaults/valid/invalid; rate/concurrency/cancel/pause nil safety
- [x] Docs/OpenSpec/ADR/blog + validators
- [x] PR/merge/master checks
