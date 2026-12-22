---
github_issue_id: 1560
github_issue_url: https://github.com/alsotoes/momo/issues/1560
github_issue_title: "⚡ Bolt: collapse CASStore.Get metadata and quarantine reads into one bbolt View"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low]
github_pr_id: 1561
---
# Change: Collapse CASStore.Get Metadata and Quarantine Reads

**PR:** https://github.com/alsotoes/momo/pull/1561

**Related Issues:** https://github.com/alsotoes/momo/issues/1560

## Why

Each successful `CASStore.Get` paid three bbolt Views (namespace lookup,
quarantine check inside `openVerifiedBlob`, and metadata/path/modtime).

## What Changes

- Read namespace, object metadata/path/modtime, and quarantine flag in one
  bbolt View (`readLiveMetaTx`), with panic-safe unlock; keep blob open outside
  any transaction for slow backends.
- Pass quarantine flag to `openVerifiedBlobWithFlag`; reuse metadata for
  inline/striped paths; extract verified-reader/missing-blob helpers for
  complexity budget.
- Add `BenchmarkCASStoreGet`; measured ~13.2 µs/op, 2365 B/op, 41 allocs/op →
  ~11.5 µs/op, 1745 B/op, 35 allocs/op.
