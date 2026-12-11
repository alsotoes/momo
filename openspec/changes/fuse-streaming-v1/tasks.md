# Tasks — Stream FUSE Writes

## Code
- [ ] Spool incoming content to a temp file while hashing (single pass).
- [ ] Persist from the spool without full-object buffering; verify digest.
- [ ] Cleanup on success, error, cancellation, and startup recovery.
- [ ] Remove the separate FUSE cap and use `[storage] max_object_size`.
- [ ] Preserve existing FUSE cache/manifest semantics.

## Tests
- [ ] Large-file write with bounded memory (allocation assertion/benchmark).
- [ ] Error paths: ENOSPC, short read, hash mismatch, cancellation.
- [ ] Existing FUSE unit/E2E suites unchanged; -race and goleak green.
- [ ] Spool cleanup after simulated crash.

## Docs
- [ ] FUSE guide: no private cap, temporary disk usage, cleanup.
- [ ] ADR synced (`make adr-sync`).
- [ ] Blog post per Rule 76.
