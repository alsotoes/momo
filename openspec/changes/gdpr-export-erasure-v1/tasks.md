# Tasks — Portable Export Archives and Verifiable Tenant Erasure

## Code
- [ ] Define archive format and streaming export/import with checksum verification and bounded memory.
- [ ] Implement tenant/bucket erasure workflow across metadata, versions, tombstones, replicas, eligible backups/snapshots.
- [ ] Integrate crypto-shredding with #1444/#1445 keys; enforce Object Lock/legal-hold refusal semantics.
- [ ] Produce auditable evidence reports and explicit POSIX/S3 error mapping; add CLI/API surface.
- [ ] Add metrics/health for export/erasure progress and failures.

## Tests
- [ ] Export/import round-trip, metadata/version preservation, corrupt/truncated archive rejection.
- [ ] Erasure removes/retires eligible data; legal-hold/object-lock protection refusal; crypto-shredding unreadability check.
- [ ] Crash/restart and multi-node tests with ephemeral ports (Rule 40); `-race`, `goleak.VerifyNone(t)`.
- [ ] Cross-protocol visibility tests and scanner-safe test secrets (Rule 29).

## Docs
- [ ] Update `docs/momofs/GDPR.md`, `docs/momofs/MULTI_TENANCY.md`, `docs/ARCHITECTURE.md` §4l, `docs/GUIDES/CONFIGURATION.md`/CLI docs, `conf/momo.conf` if keys.
- [ ] Document legal-hold/object-lock and protocol tenant boundaries.
- [ ] ADR synced (`make adr-sync`).
- [ ] Blog post per Rule 76.
- [ ] `make blog-check` and `make adr-sync-check`.
