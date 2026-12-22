---
github_issue_id: 1463
github_issue_url: https://github.com/alsotoes/momo/issues/1463
github_issue_title: "feat(storage): add progressive file layout and large-object striping"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, design, triage]
github_pr_id:
---
# Change: Progressive File Layout and Large-Object Striping

**PR:** https://github.com/alsotoes/momo/pull/1530

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1463 (business brief)
- https://github.com/alsotoes/momo/issues/1462 (inline small files)
- https://github.com/alsotoes/momo/issues/1427 (erasure coding)
- https://github.com/alsotoes/momo/issues/1438 (placement identity)

## Why

Lustre's Progressive File Layout (PFL) lets a file evolve from inline/small layout to striped layout as it grows, transparent to readers. Momo currently replicates/streams objects whole; large objects cannot use parallel multi-node stripe reads and have no layout descriptor. PFL provides a foundation for large-object performance without forcing erasure coding on every object.

## What Changes

- Layout descriptor in object metadata: inline (when #1462 enabled), single blob, or striped (stripe size, part count, placement descriptor).
- Explicit growth thresholds and transition rules (default-preserving; disabled by default); writes build the required layout and readers reconstruct transparently with verified parts.
- Parallel multi-node read path for striped objects; bounded streaming/memory; multipart and FUSE composition documented.
- Placement fingerprint requirement (#1438) before striping is usable across nodes; repair/scrub integrates with #1439/#1440; EC (#1427) remains a separate durability policy that may use shard layout later.
- Explicit migration/tooling only; no silent conversion of existing objects.

## Non-Goals

- Erasure-coded durability or parity (#1427).
- Tiering/HSM (#1453) or changing content hashes.
- Server-side compute/vector search.

## Impact

- **Principles**: HPC Ready, Fast Recovery, Multi-Scheme Replication, Customer-Transparent Complexity.
- **Performance**: parallel stripe reads for large files; bounded metadata per object.
- **Compatibility**: disabled/whole-blob default; mixed-version compatibility rules documented.
