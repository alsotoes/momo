---
github_issue_id: 1452
github_issue_url: https://github.com/alsotoes/momo/issues/1452
github_issue_title: "feat(metadata): add dynamic metadata shard splitting"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium, design]
github_pr_id:
---
# Change: Dynamic Metadata Shard Splitting

**PR:** https://github.com/alsotoes/momo/pull/1517

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1452 (tracking)
- https://github.com/alsotoes/momo/issues/1403 (adaptive umbrella)

## Why

The metadata ring had a fixed 256-shard ceiling. Growing metadata volume needs a
versioned, bounded split protocol that preserves quorum and existing data.

## What Changes

- Versioned `Ring`: starts at 256 shards; `BeginSplit(dryRun, maxShards)` plans
  a doubled shard count (capped, default cap 65536), increments version, and
  enters migrating state with `pendingShards`; `CompleteSplit` commits atomically
  under the ring lock; `AbortSplit` discards pending; `SplitState` exposes
  version/old/new/migrating.
- During migration `MigrationReplicas(key,M)` returns the deduped union of old
  and pending replica sets (bounded to 2M) so writes reach both sides and reads
  pick the newest vector-clock record; `MetadataRPCProvider` routes metadata
  reads/writes/deletes through the union while migrating.
- `MaybeSplit(objects, SplitPolicy)` triggers at threshold (0 disables), honors
  `MaxShards`, dry-run, and no-ops when already migrating; `[momofs]`
  `metadata_shard_split_threshold`, `metadata_shard_split_max`,
  `metadata_shard_split_dry_run`; `PutMetadata` checks the threshold using CAS
  object stats when configured.
- Existing default 256-shard deployments unchanged; tests cover lifecycle,
  union inclusion, trigger/cap, abort; ring operations/rebuild keep deterministic
  mapping. OpenSpec/docs/ADR no-blog.

## Non-Goals

- No automatic merge/rollback scheduler beyond explicit AbortSplit; no online
  background record copying (writes/repairs via union converge); no on-disk
  format change; no new dependency.
