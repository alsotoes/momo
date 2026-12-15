# Tasks — Inline Small Files (Data-on-MDT)

## Code
- [ ] Add bounded `[storage] inline_max_size` config parsing/validation (default 0) and capability plumbing.
- [ ] Extend object metadata/storage path to persist inline payloads with checksum/refcount/version/S3-metadata handling.
- [ ] Implement transparent read and spill-to-BlobStore on growth/rewrite; preserve verify-on-read.
- [ ] Integrate encryption-at-rest wrapping and metadata replication payload bounds; reject oversized peer records.
- [ ] Add metrics for inline vs blob-backed reads/writes and metadata footprint.

## Tests
- [ ] Small/boundary/large round-trip; default disabled preserves behavior.
- [ ] Corrupt inline verify failure, delete/GC/version/tombstone/dedup tests.
- [ ] Encryption and metadata replication composition/rejection tests across protocols.
- [ ] `goleak.VerifyNone(t)` where applicable, `-race`, benchmarks for small/large cutover; ephemeral ports where network (Rule 40).

## Docs
- [ ] Update `docs/ARCHITECTURE.md`, `docs/GUIDES/CONFIGURATION.md`, `conf/momo.conf`, `docs/momofs/LIMITATIONS.md`/`ROADMAP.md`.
- [ ] ADR synced (`make adr-sync`).
- [ ] Blog post per Rule 76.
- [ ] `make blog-check` and `make adr-sync-check`.
