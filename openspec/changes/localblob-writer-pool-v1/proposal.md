---
github_issue_id: 1558
github_issue_url: https://github.com/alsotoes/momo/issues/1558
github_issue_title: "⚡ Bolt: pool 64 KiB buffered writer in LocalBlobStore.PutBlob"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low]
github_pr_id: 1559
---
# Change: Pool LocalBlobStore 64 KiB Write Buffer

**PR:** https://github.com/alsotoes/momo/pull/1559

**Related Issues:** https://github.com/alsotoes/momo/issues/1558

## Why

`LocalBlobStore.PutBlob` allocated a fresh 64 KiB `bufio.Writer` per object,
creating avoidable garbage on small-object writes.

## What Changes

- Pool fixed 64 KiB write buffers in `sync.Pool` via `borrowBlobWriter` /
  `releaseBlobWriter`; reset to `io.Discard` before returning, including on
  copy/flush error paths.
- Preserve fsync/durability semantics; add `BenchmarkLocalWriteSmall`.
- Measured (4 KiB, fsync disabled): ~35.3 µs/op, 66.9 KiB/op, 20 allocs/op →
  ~27.0 µs/op, 1.29 KiB/op, 17 allocs/op.
