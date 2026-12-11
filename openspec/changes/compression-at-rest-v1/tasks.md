# Tasks — Transparent Compression at Rest

## Code
- [ ] `[storage] compression` / `compression_level` / `compression_min_size`
  parsing and validation.
- [ ] `CompressedBlobStore` wrapper with magic/codec/plain-size header; raw
  fallback when compression does not help.
- [ ] Insert below encryption in the storage factory; forward `SetSyncEnabled`
  and presence capabilities.
- [ ] Plaintext hashing/verify-on-read compose with decompression.

## Tests
- [ ] Round-trip: compressible, incompressible, empty, and tiny objects.
- [ ] Legacy raw blobs remain readable; corrupt compressed blobs fail verify.
- [ ] Composition with encryption and each backend (local, volume, S3 mock).
- [ ] Config defaults, overrides, and invalid values.

## Docs
- [ ] `docs/GUIDES/CONFIGURATION.md` documents the three keys and range cost.
- [ ] `conf/momo.conf` sample.
- [ ] ADR synced (`make adr-sync`).
- [ ] Blog post per Rule 76.
