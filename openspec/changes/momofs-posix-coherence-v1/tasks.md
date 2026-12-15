# Tasks — MomoFS POSIX Coherence

## Code
- [ ] Define and document byte-range/mmap write semantics and conflict policy.
- [ ] Refactor FUSE write handle to preserve partial/range updates through Flush/fsync without whole-blob clobbering.
- [ ] Implement POSIX advisory lock manager with expiry/lease coordination and bounded state.
- [ ] Make CAS GC/scrub/rebuild respect open handles and in-flight writes; add error mapping to POSIX constants.
- [ ] Add lock/flush metrics and health observability.

## Tests
- [ ] Concurrent non-overlapping/overlapping range writes and mmap flush/remount tests.
- [ ] Lock shared/exclusive/contention/expiry tests, local and multi-node where feasible.
- [ ] GC/scrub/rebuild coexistence tests with open handles; crash/remount tests.
- [ ] `goleak.VerifyNone(t)`, `-race`, FUSE mount E2E self-skipping without `/dev/fuse`, ephemeral ports (Rule 40).

## Docs
- [ ] Update `docs/ARCHITECTURE.md` §4i, `openspec/changes/r4-momofs/tasks.md`, `docs/momofs/MOUNT_USER_GUIDE.md`, config docs if keys added.
- [ ] Document unsupported POSIX surfaces explicitly.
- [ ] ADR synced (`make adr-sync`).
- [ ] Blog post per Rule 76.
- [ ] `make blog-check` and `make adr-sync-check`.
