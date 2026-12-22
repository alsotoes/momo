---
github_issue_id: 1556
github_issue_url: https://github.com/alsotoes/momo/issues/1556
github_issue_title: "⚡ Bolt: single bbolt View for CASStore.GetMeta"
github_issue_state: CLOSED
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low]
github_pr_id: 1557
---
# Change: Single bbolt View for CASStore.GetMeta

**PR:** https://github.com/alsotoes/momo/pull/1557

**Related Issues:** https://github.com/alsotoes/momo/issues/1556

## Why

`CASStore.GetMeta` opened two bbolt read transactions (`lookupHash` then
object metadata/path/modtime), adding overhead to the HEAD/query metadata path.

## What Changes

- Collapse namespace lookup + object metadata/path/modtime into one bbolt View
  in `readMetaLocalTx` and reuse one `[]byte(name)` conversion.
- Remove now-unused `lookupHash` helper; preserve ENOENT/EBADMSG/panic errors.
- Add `BenchmarkCASStoreGetMeta` regression benchmark; measured ~2500 →
  ~2070 ns/op, 1648 → 1344 B/op, 30 → 27 allocs/op.
