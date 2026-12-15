# Tasks — Raw Backend Compaction

## Code
- [ ] Design and implement extent/free-list reuse or crash-safe compaction for `RawBlobStore` preserving `raw_alloc` recovery.
- [ ] Add bounded maintenance/trigger config and metrics (used/free/fragmented bytes, compaction success/failure).
- [ ] Enforce max object size/overflow guards and ENOSPC behavior unchanged.
- [ ] Preserve idempotent dedup Puts and restart recovery.

## Tests
- [ ] Allocator reuse/fragmentation/delete/reuse table tests with bounded fixtures.
- [ ] Crash/restart and interrupted-compaction recovery tests; live blob hash verification.
- [ ] Oversized object/overflow/ENOSPC tests; `-race`; `goleak.VerifyNone(t)` for background maintenance; ephemeral ports not required.

## Docs
- [ ] Update `docs/ARCHITECTURE.md` backend section, `docs/GUIDES/CONFIGURATION.md`, `conf/momo.conf`, `docs/REFERENCE/ADAPTIVE_GAPS.md` if applicable.
- [ ] ADR synced (`make adr-sync`).
- [ ] Blog post per Rule 76.
- [ ] `make blog-check` and `make adr-sync-check`.
