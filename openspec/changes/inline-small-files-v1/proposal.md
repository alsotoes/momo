---
github_issue_id: 1462
github_issue_url: https://github.com/alsotoes/momo/issues/1462
github_issue_title: "feat(storage): store small blobs inline in object metadata (Data-on-MDT)"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium, design]
github_pr_id:
---
# Change: Inline Small Blobs in Metadata

**PR:** https://github.com/alsotoes/momo/pull/1528

**Related Issues:** https://github.com/alsotoes/momo/issues/1462

## Why

Tiny objects paid backend blob-store latency. Data-on-MDT stores small payloads
inline in metadata without changing content hashes or APIs.

## What Changes

- `[storage] inline_max_size` (0..65536, default 0 disabled) + `CASStore.
  SetInlineMaxSize`; eligible puts (content present, size > 0 <= threshold, exact
  length) store payload in `inline_blobs` bucket in the metadata transaction and
  skip the blob backend; Get returns bytes directly; oversized/content mismatch
  falls back to blob path.
- Factory disables inline when at-rest encryption or gzip compression is active
  (audit log), preserving composition safety; GC orphan deletion removes inline
  entries; default 0 preserves behavior exactly.
- Tests threshold/validation/placement/round-trip/fallback/restart; docs/conf/
  OpenSpec/ADR no-blog. Replication of inline payloads to peers is follow-up.

## Non-Goals

- No content-hash/API change, no silent rewrite of existing blobs, no inline
  storage under encryption/compression, no large-object striping (#1463).
