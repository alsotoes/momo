# Tasks — Progressive File Layout

## Code
- [ ] Define bounded layout descriptor/metadata encoding with backward-compatible default.
- [ ] Add explicit config thresholds/validation; wire write path transitions (inline -> blob -> striped where applicable).
- [ ] Implement parallel striped read/verify/reassembly with bounded streaming; wire S3 multipart and momofs paths.
- [ ] Enforce placement fingerprint check and mixed-version refusal; integrate scrub/rebuild/GC/version lifecycle.
- [ ] Add metrics for layout transitions, stripe reads, and part failures.

## Tests
- [ ] Layout threshold/transition round-trip tests; default disabled unchanged.
- [ ] Parallel read benchmark and missing/corrupt part error tests; multipart/FUSE tests.
- [ ] Placement mismatch/mixed-version refusal and repair lifecycle tests; `-race`, `goleak.VerifyNone(t)`, ephemeral ports (Rule 40).

## Docs
- [ ] Update `docs/ARCHITECTURE.md`, `docs/GUIDES/CONFIGURATION.md`, `conf/momo.conf`, `docs/momofs/LIMITATIONS.md`/`ROADMAP.md`.
- [ ] ADR synced (`make adr-sync`).
- [ ] Blog post per Rule 76.
- [ ] `make blog-check` and `make adr-sync-check`.
