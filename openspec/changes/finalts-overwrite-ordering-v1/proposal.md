---
github_issue_id: 1473
github_issue_url: https://github.com/alsotoes/momo/issues/1473
github_issue_title: "bug(storage): enforce authoritative finalTs ordering on overwrites during mixed-mode writes"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [bug, go, severity:high, data-corruption, correctness, triage]
github_pr_id:
---
# Change: Authoritative finalTs Ordering on Overwrites

**PR:** https://github.com/alsotoes/momo/pull/1477

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1473 (business brief)
- https://github.com/alsotoes/momo/issues/1425 (replication-order correctness; scoped out follow-up)
- https://github.com/alsotoes/momo/issues/1146 (dynamic replication order)

## Why

Mixed-mode transitions (`Chain`/`Splay` vs parallel `PrimarySplay`) and
concurrent client uploads can deliver an older write after a newer one. The
storage core recorded modtime with `time.Now()` and overwrote namespace,
object refcount, paths, and tombstones unconditionally, so a delayed stale
write could silently win.

## What Changes

- Propagate the handshake `finalTs` into the storage overwrite path for
  server-coordinated writes (including dedup metadata updates) through an
  optional `TimestampedStore` capability.
- When `finalTs > 0`, store it as the authoritative modtime and ignore a stale
  overwrite whose `finalTs` is older than the stored modtime, after draining
  the incoming content.
- A stale write changes no blob storage, object refcount, namespace, path,
  tombstone, S3 side effects, or quorum metadata publication.
- Keep `Store.Put` and `PutWithMetadata` zero-timestamp callers backward
  compatible with legacy wall-clock/unconditional behavior.

## Non-Goals

- Changing metadata RPC vector-clock semantics.
- Adding a new configuration knob; legacy callers remain compatible without
  one.
- Changing delete/tombstone timestamp policy beyond overwrite ordering.

## Impact

- **Principles**: Read From Any Node, Self-Healing, Customer-Transparent Complexity.
- **Storage**: last authoritative write wins under out-of-order delivery.
- **Compatibility**: legacy zero-timestamp callers and stores without the
  optional capability keep their behavior.
