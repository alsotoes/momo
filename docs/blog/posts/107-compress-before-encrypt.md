---
title: "Compress Before Encrypt, and Never Trust the Header"
date: "2026-12-19T04:00:00Z"
draft: false
post_type: architecture
tags:
  - storage
  - compression
  - encryption
  - integrity
categories:
  - storage
summary: "Add opt-in transparent gzip compression at rest as the outermost blob wrapper: compress plaintext then encrypt, with a fixed 16-byte header, legacy raw reads, raw fallback for incompressible data, and bounded exact-length decompression."
artifacts: [{type: spec, path: openspec/changes/compression-at-rest-v1}, {type: adr, path: docs/adr/0115-compression-at-rest-v1.md}, {type: issue, id: "1426"}]
related: ["106-cooperative-cache-hint-not-replica", "108-self-drain-with-a-safe-abort"]
difficulty: "intermediate"
pattern: "compress-before-encrypt"
teaches:
  - "Why compression must sit above encryption in the blob wrapper stack"
  - "How a fixed header keeps legacy blobs readable and incompressible blobs small"
  - "Why declared plaintext length and exact decompression bound gzip bombs"
---

Text, logs, JSON, and backups compress well. Storing them verbatim wastes
capacity and multiplies rebuild traffic. But compression crosses encryption,
content hashing, legacy data, and untrusted headers, so the ordering and bounds
matter more than the codec.

## The Real Problem

Every backend stored blob bytes exactly as uploaded. Turning on gzip after the
fact would change bytes under a content-addressed key unless reads decompress
transparently and integrity stays on the plaintext SHA-256. Existing blobs
cannot be rewritten in place, and compressed streams can expand without bound
if a header lies.

## The Tempting Wrong Answers

**Compress ciphertext.** Encrypted bytes are incompressible; the wrapper gains
nothing and wastes CPU.

**Put compression inside encryption.** Then encryption wraps plaintext and the
outer layer would need to decrypt before decompressing, but the stack order
decides bytes: only an outermost compressor sees plaintext before encryption
sees it.

**Hash compressed bytes.** The content address and dedup contract are over
plaintext; hashing the compressed stream breaks dedup and client verification.

**Store a gzip stream unconditionally.** Random payloads grow slightly. A raw
fallback inside the wrapper keeps expansion to the fixed header.

## The Solution

### Ordering in the storage stack

The factory wraps the backend with encryption first, then the compression
wrapper on top when `[storage] compression=gzip` is set:

`CompressedBlobStore(EncryptedBlobStore(backend))`

Writes flow plaintext -> compress -> encrypt -> backend; reads invert both
layers. Verify-on-read, scrub, rebuild, and dedup still see plaintext bytes, so
the content hash never changes.

### Fixed header, legacy raw reads

Each wrapper-written blob begins with a 16-byte header: magic `MOMC`, version
1, codec (`0` raw, `1` gzip), reserved bytes, and the 64-bit plaintext size.
Blobs that do not start with a valid version-1 header are legacy raw data and
are replayed unchanged. Unknown codecs and declared plaintext above the resolved
max object size fail with `EBADMSG`.

### No expansion beyond the header

Writes spool the input, then gzip it when it meets `compression_min_size`.
If gzip is not strictly smaller, the wrapper stores the 16-byte header plus raw
plaintext. Empty and tiny objects take the raw path.

### Bounded decompression

Reads cap decompressed bytes at the declared plaintext size, reject trailing
expanded bytes, and enforce the gzip trailer, so a corrupt or hostile stream
fails instead of expanding without bound. Streaming uses temp-file spools and
adds no goroutines.

### Config

`[storage]` gains three validated keys: `compression = none|gzip` (default
`none`), `compression_level = 1..9` (default `5`), and
`compression_min_size >= 1` (default `1024`). Invalid values fail configuration
load with `EINVAL`.

## The Principle

> **Compress plaintext before encrypting it, keep the content hash on the
> plaintext, make the wrapper invisible to legacy and incompressible data, and
> bound decompression by a declared length.**
>
> **Applies when**: blobs are immutable and byte streams, encryption is a
> wrapper, and legacy data must remain readable without migration.
> **Doesn't apply**: random-access compression with per-range seeks, mutable
> objects, or compressing already-encrypted bytes.

## How We Verified

- Round-trip tests cover compressible text (stored smaller with gzip header),
  incompressible random data (raw header fallback, exactly header+payload),
  tiny and empty payloads, and legacy blobs without a header.
- Bounds tests cover unknown codecs, oversized declared plaintext, corrupt gzip
  streams, wrong declared length, and constructor validation.
- Capability forwarding tests cover `SetSyncEnabled`, `BlobExists`,
  `SyncBlob`/`SyncDir` fallback, delete, and close.
- Composition tests cover encrypted compressed storage (`inner` sees no
  plaintext) and a full CAS store round-trip with encryption and verify-on-read.
- Storage config tests cover defaults, valid overrides, unknown codec, out-of-
  range levels, and non-positive thresholds (`EINVAL`).
- Build, vet, gofmt, linter, full tests, focused race tests, and documentation
  validators pass.

## What Could Go Wrong (Failure Modes)

- **CPU cost on write.** Compression spools and compresses per object; level 5
  is the default trade-off and incompressible data is detected by size compare.
- **S3 range reads.** The storage wrapper decompresses from the start of the
  stream; a range read discards bytes up to the range start. This is documented
  as the v1 cost; shard-level random access is a non-goal.
- **Corrupt compressed blob.** Gzip/header errors return `EBADMSG`; plaintext
  verify-on-read also catches tampering at EOF.
- **Temp disk use.** Large writes spool under daemon data; temp files are
  removed on every path (success and error).

## When NOT to Use This

Do not enable compression for already-compressed media or encrypted payloads
you store yourself, and do not expect random-access range seeks to avoid
decompressing earlier bytes in v1. Keep `compression=none` for latency-critical
incompressible workloads.

## References / Dig deeper

- Specification: `openspec/changes/compression-at-rest-v1/`
- Architecture decision: `docs/adr/0115-compression-at-rest-v1.md`
- Sibling post: [A Cache Is a Hint, Not a Replica](/blog/posts/106-cooperative-cache-hint-not-replica/)
- Configuration and stack: `docs/GUIDES/CONFIGURATION.md` (`[storage]`), `docs/ARCHITECTURE.md` (§4e-bis), `conf/momo.conf`
- Standards: [docs/CORE/STANDARDS.md](../CORE/STANDARDS.md)
- Code: `src/storage/compressed_blobstore.go`, `src/storage/factory.go`, `src/common/config.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1426
