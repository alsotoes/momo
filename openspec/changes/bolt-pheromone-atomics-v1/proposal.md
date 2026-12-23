---
github_issue_id: 1635
github_issue_url: https://github.com/alsotoes/momo/issues/1635
github_issue_title: "perf(momofs): complete remaining Bolt hot-path items (B1/B3/B7/B8)"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, testing, severity:low, design]
github_pr_id: 1684
---
# Change: Lock-Free Pheromone Trails and Zero-Alloc Ring Lookup (Bolt B1/B3/B7/B8)

**PR:** https://github.com/alsotoes/momo/pull/1684

**Related Issues:** https://github.com/alsotoes/momo/issues/1635

## Why

Of the four remaining Bolt hot-path items in `docs/momofs/PERFORMANCE_SECURITY.md`,
B8 (pheromone routing) used an RWMutex-protected map on the client selection
path and B3 (integer-only hash ring) still allocated a `[]byte(key)` copy per
lookup; B1 and B7 needed an honest audit rather than code.

## What Changes

- B8: `antColonyRouter` stores trails as float64 bits in a fixed
  `[4096]atomic.Uint64` table (CAS updates, lock-free reads) with a
  mutex-guarded overflow map for out-of-range node ids; lazy evaporation is
  claimed by one atomic CAS; adaptive tuning state stays behind a small mutex.
  `BenchmarkPheromoneSelectReplica` ~97 → ~74 ns/op, 0 allocs.
- B3: `crc32Key` hashes string keys without the `[]byte` copy; ring `Lookup`
  is 0 B/op, 0 allocs/op (was 24 B/op, 1 alloc); pinned to stdlib
  `crc32.Checksum` in `TestCRC32KeyMatchesStdlib`; new ring benchmarks.
- B1: documented as partially achieved with existing `GetMeta`/`Get`
  benchmark numbers (remaining allocations are bbolt internals, retained by
  design).
- B7: documented not applicable — the client tries replicas sequentially with
  one deadline per attempt; no per-chunk deadlines exist.
- Tests: overflow path, lazy evaporation claim, concurrent table/overflow
  access under `-race`.

## Non-Goals

- No change to the `PheromoneRouter` interface, tuning formulas or selection
  distribution; no parallel chunked fetch path.
