---
github_issue_id: 1458
github_issue_url: https://github.com/alsotoes/momo/issues/1458
github_issue_title: "feat(momofs): add POSIX byte-range writes, mmap, and distributed locks"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, design, triage]
github_pr_id:
---
# Change: MomoFS POSIX Coherence — Byte-Range Writes, mmap, and Distributed Locks

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1458 (business brief)
- https://github.com/alsotoes/momo/issues/1443 (read consistency)
- https://github.com/alsotoes/momo/issues/1452 (metadata shard splitting)

## Why

MomoFS currently buffers FUSE writes per handle and materializes a whole blob on Flush. `r4-momofs` still records mmap/byte-range correctness, POSIX locks, and scrub/heal/GC coexistence as follow-ups. Concurrent POSIX clients need coherent partial writes and locks without corrupting content-addressed blobs or interrupting rebuild/GC.

## What Changes

- Define and implement byte-range write/mmap semantics over the CAS-backed filesystem, including crash-safe flush and conflict behavior.
- Add POSIX advisory locking (shared/exclusive, lifetime/expiry, cross-node coordination through lease/metadata seams where needed).
- Ensure FUSE operations coexist with R2 scrub/heal, quarantine, and GC without orphaning live files or losing data.
- Document supported and unsupported POSIX surfaces honestly.

## Non-Goals

- Full POSIX ACLs, quotas, or snapshots.
- Replacing FUSE with a kernel client.
- Extent-level distributed lock manager complexity beyond file/range needed for v1.

## Impact

- **Principles**: Customer-Transparent Complexity, Self-Healing, HPC Ready, Zero SPOF.
- **Operations**: concurrent mounts become safe; locks bounded by timeout/lease.
- **Compatibility**: existing whole-file writes remain valid; mixed clients see documented semantics.
