# Tasks — Filtered Metadata Search and Secondary Indexes

## Code
- [ ] Define supported filter matrix/API/CLI surface and bounded validation rules.
- [ ] Add transactional BoltDB secondary indexes for ratified fields with write/delete/version hooks and rebuild/repair path.
- [ ] Implement local search + distributed shard-owner/scatter query with deadlines, pagination, ACL/tenant enforcement.
- [ ] Add metrics/health for query latency, partial failures, index size/rebuild.

## Tests
- [ ] Index maintenance/query/pagination/crash/restart/rebuild tests; no-full-scan assertion.
- [ ] Tenant/ACL isolation and partial peer-failure tests; filter bound/DoS tests.
- [ ] `-race`, `goleak.VerifyNone(t)` if background index work, benchmarks for indexed query; ephemeral ports (Rule 40) for network queries.

## Docs
- [ ] Update `docs/ARCHITECTURE.md` §4j, `docs/momofs/AI_SEARCH.md`, API/CLI/config docs, `conf/momo.conf` if keys.
- [ ] ADR synced (`make adr-sync`).
- [ ] Blog post per Rule 76.
- [ ] `make blog-check` and `make adr-sync-check`.
