# Tasks — Scheduled Metadata Snapshots, PITR, and Restore Verification

## Code
- [ ] Add explicit `[momofs]` metadata snapshot interval/retention config parsing and validation; preserve disabled default.
- [ ] Implement periodic snapshot writer using existing BoltDB `WriteTo`/`Backup` semantics with atomic temp-file + fsync + rename.
- [ ] Implement retention pruning, crash/restart cleanup of temp files, and restore verification hooks.
- [ ] Evaluate and document whether a metadata WAL/journal is required for PITR; add only if specified and validated.
- [ ] Add metrics/health fields for last success age, failure count, retained snapshots (relative names only).

## Tests
- [ ] Schedule/retention/config validation table tests, including invalid values and zero default.
- [ ] Atomic write/crash simulation test: temp file ignored, valid snapshot restored.
- [ ] Restore verification success/corrupt/truncated tests.
- [ ] `goleak.VerifyNone(t)`, `-race`, ephemeral ports where network paths are exercised (Rule 40).
- [ ] Integration restore drill: write metadata -> snapshot -> corrupt/replace DB -> restore -> verify.

## Docs
- [ ] Update `docs/momofs/RECOVERY.md`, `docs/ARCHITECTURE.md` §4j/§7b, `docs/GUIDES/CONFIGURATION.md`, `conf/momo.conf`.
- [ ] Document RPO/RTO and restore runbook.
- [ ] ADR synced (`make adr-sync`).
- [ ] Blog post per Rule 76 (or documented no-blog if truly internal).
- [ ] `make blog-check` and `make adr-sync-check`.
