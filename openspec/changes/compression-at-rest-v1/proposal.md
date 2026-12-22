---
github_issue_id: 1426
github_issue_url: https://github.com/alsotoes/momo/issues/1426
github_issue_title: "feat(storage): transparent compression at rest"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation]
github_pr_id:
---
# Change: Transparent Compression at Rest

**PR:** https://github.com/alsotoes/momo/pull/1507

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1426 (business brief)

## Why

Blob bytes are stored verbatim on every backend. Text, logs, JSON, and many
backup payloads compress well; storing them raw wastes capacity and amplifies
rebuild/shed traffic. Compression should be a storage-layer concern, invisible
to clients and to the content-addressing contract.

## What Changes

- `[storage] compression = none|gzip` (default none), `compression_level`, and
  `compression_min_size`.
- A `CompressedBlobStore` wrapper placed **above** encryption (outermost
  wrapper): plaintext -> compress -> encrypt -> backend, so stored bytes are
  ciphertext and reads invert both layers (the earlier "below encryption"
  wording was corrected during implementation research).
- A small fixed 16-byte per-blob header carries magic `MOMC`, version, codec
  (`0` raw, `1` gzip), and plaintext size. Blobs without a valid header (all
  existing data) are read as raw. No expansion beyond the header: when gzip is
  not smaller, the wrapper stores header + raw plaintext.
- Bounded decompression: declared plaintext above the resolved max object size
  is rejected with `EBADMSG`; reads enforce exact plaintext length and the gzip
  trailer. Compression spools to temp files under the daemon data dir (bounded
  memory; no goroutines added).
- Content hashing, deduplication, verify-on-read, scrub, and rebuild continue
  to operate on the plaintext.
- Optional capabilities of the wrapped store (`SetSyncEnabled`, presence
  checks) are forwarded.

## Non-Goals

- zstd or other dependencies in v1 (stdlib gzip only).
- Per-tenant or per-bucket compression policy.
- Random-access or shard-level decompression; range reads decompress the whole
  object in v1.
- Migrating existing blobs (compression applies to new writes).
