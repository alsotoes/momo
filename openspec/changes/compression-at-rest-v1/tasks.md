# Tasks — Transparent Compression at Rest

## Code
- [x] `[storage] compression` / `compression_level` / `compression_min_size`
  parsing and validation.
- [x] `CompressedBlobStore` wrapper with magic/codec/plain-size header; raw
  fallback when compression does not help.
- [x] Insert below encryption in the storage factory; forward `SetSyncEnabled`
  and presence capabilities.
- [x] Plaintext hashing/verify-on-read compose with decompression.

## Tests
- [x] Round-trip: compressible, incompressible, empty, and tiny objects.
- [x] Legacy raw blobs remain readable; corrupt compressed blobs fail verify.
- [x] Composition with encryption and each backend (local, volume, S3 mock).
- [x] Config defaults, overrides, and invalid values.

## Docs
- [x] `docs/GUIDES/CONFIGURATION.md` documents the three keys and range cost.
- [x] `conf/momo.conf` sample.
- [x] ADR synced (`make adr-sync`).
- [x] Blog post per Rule 76.
