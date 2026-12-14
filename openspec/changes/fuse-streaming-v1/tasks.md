# Tasks — Stream FUSE Writes

## Code
- [x] `Create` spools incoming content to a temp file while hashing (single pass).
- [x] Persist from the spool without full-object buffering; verify digest.
- [x] Cleanup on success, error, cancellation; sweep stale spools on construction
  when a spool directory is configured.
- [x] `WithSpoolDir` option; wire `daemon.Data/fuse-spool` in `runFuseMount`.
- [x] Pass `[storage] max_object_size` into the mounted filesystem.
- [x] Preserve existing FUSE cache/manifest semantics.

## Tests
- [x] Multi-MiB stream through the spool (bounded memory path).
- [x] Error paths: ENOSPC, read error, over-limit, spool-directory error.
- [x] Existing FUSE unit/E2E suites unchanged; -race and goleak green.
- [x] Spool cleanup on success/error; stale sweep removes old spools only.
- [x] `runFuseMount` passes storage limit and spool directory.

## Docs
- [x] FUSE guide: no private cap, temporary disk usage, cleanup.
- [x] ADR synced (`make adr-sync`).
- [x] Blog post per Rule 76.
