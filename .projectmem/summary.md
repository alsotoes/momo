# projectmem - momo

_Last updated: 2026-12-18_

## Project purpose
Replace this placeholder with a concise description of what this project does, who it serves, and the main technologies or runtime assumptions.

## Recent issues
- [DONE] #legacy_ec6d Legacy issue: fix(security): add nosecret so scanners wont jump (fixed)
- [DONE] #legacy_df60 Legacy issue: Merge pull request #1374 from alsotoes/fix/1373-part-digest-check (fixed)
- [DONE] #legacy_c773 Legacy issue: fix(s3): verify part digests before recovering an upload (#1373) (fixed)
- [DONE] #legacy_99d0 Legacy issue: Merge pull request #1368 from alsotoes/fix/1367-ephemeral-test-ports (fixed)
- [DONE] #legacy_2c7f Legacy issue: fix(ci): bind ephemeral ports in transport tests (#1367) (fixed)

## Decisions
- ...2 earlier decisions not shown (`pjm search`, or `search_events(query)` via MCP)
- Refactor: refactor(server): decompose ChangeReplicationModeServer (#1393) [src/server/replication.go]
- Refactor: refactor(server): decompose Daemon into a daemonRuntime (#1395) [src/server/daemon_runtime.go]
- Refactor: refactor(server): inject per-node replication state (#1149 Phase 3) [src/momo.go]
- Refactor: refactor(adaptive): share the EWMA learner (#1404) [src/common/adaptive/learner.go]
- Refactor: refactor(config): extract server validation to satisfy the complexity gate (#1417) [src/common/config.go]
- Refactor: refactor(server): rename shadowing cap variable (#1419) [src/server/deadlines.go]
- Refactor: refactor(p2p): extract timeout parsing and peer registration for the complexity gate (#1421) [src/common/config.go]
- Refactor: refactor(transport): share native timeout helpers and simplify server config (#1434) [src/common/config.go]
- Refactor: refactor(transport): share native control handlers (#1434) [src/transport/momo_quic.go]
- Refactor: refactor(storage): decompose finalTs write path for Sonar gates (#1473) [src/server/file.go]
- Refactor: refactor(storage): bundle PutWithMetadata fields for Sonar parameter gate (#1473) [src/p2p/metadata_rpc.go]
- Refactor: refactor(replication_order): address Sonar gates for #1474 [src/client/client.go]
- Refactor: refactor(metrics): reduce GetMetrics complexity for Sonar gate (#1475) [src/metrics/metrics.go]
- Refactor: refactor(metrics): extract peer digest delta helper for Sonar gate (#1480) [src/metrics/metrics.go]
- Refactor: refactor(server): extract finalize observation helper for Sonar gate (#1483) [src/server/daemon_runtime.go]

## Notes
- New feature: feat(replication_order): add trusted PrimarySplay feedback, warn mode, and guardrails (#1474) [src/client/client.go]
- Merge: Merge pull request #1478 from alsotoes/feat/1474-primarysplay-feedback-guardrails
- New feature: feat(replication_order): add SWIM gossip aggregation, decay, size buckets, and persistence (#1475) [src/common/config.go]
- Merge: Merge pull request #1479 from alsotoes/feat/1475-swim-stigmergy
- Merge: Merge pull request #1481 from alsotoes/fix/1480-replication-order-runtime
- Merge: Merge pull request #1484 from alsotoes/fix/1483-peer-hop-observation
- Merge: Merge pull request #1487 from alsotoes/enhancement/1486-contributor-pr-rules
- Merge: Merge pull request #1485 from hanming5/fix/volume-payload-len-cap
- Merge: Merge pull request #1490 from alsotoes/docs/blog-097-why-no-two-phase-commit
- Merge: Merge pull request #1492 from alsotoes/docs/steering-workflow-fixes-v1

## Key files
- `src/common/config.go`
- `docs/GUIDES/CONFIGURATION.md`
- `.github/data/benchmark_history.csv`
- `docs/ARCHITECTURE.md`
- `conf/momo.conf`
- `docs/REFERENCE/ADAPTIVE_GAPS.md`
- `docs/GUIDES/TESTING.md`
- `src/transport/s3_communicator.go`
- `src/server/daemon_runtime.go`
- `docs/REFERENCE/POLYMORPHIC_SYSTEM.md`
- `src/client/client.go`
- `docs/blog/posts/086-gossip-needs-its-own-timeouts.md`
- `docs/REFERENCE/COMPATIBILITY.md`
- `src/transport/s3_uploadpartcopy_test.go`
- `src/transport/s3_copy_helpers_test.go`
- `src/transport/s3_multipart_manifest_test.go`
- `docs/blog/posts/079-daemon-runtime-decomposition.md`
- `docs/blog/posts/080-the-knobs-you-cannot-turn.md`
- `src/common/config_rebalance_test.go`
- `docs/blog/posts/093-warn-before-you-rewire.md`

## Open questions
- None logged yet.
