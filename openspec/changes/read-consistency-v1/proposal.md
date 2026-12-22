---
github_issue_id: 1443
github_issue_url: https://github.com/alsotoes/momo/issues/1443
github_issue_title: "feat(consistency): add tunable read quorum and critical-read consistency"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium, design]
github_pr_id:
---
# Change: Tunable Read Quorum and Critical-Read Consistency

**PR:** https://github.com/alsotoes/momo/pull/1509

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1443 (tracking)
- https://github.com/alsotoes/momo/issues/1427 (EC read-quorum hook)
- https://github.com/alsotoes/momo/issues/1425 (dynamic replication order)

## Why

Writes support `write_quorum` and metadata writes use W-of-M, but reads were
always any-replica/single-survivor. Critical reads could not demand quorum and
there was no explicit policy or error mapping when too few replicas answered.

## What Changes

- Optional `[consistency] read_quorum = any|quorum|all` (default `any`); invalid
  values fail config load with `EINVAL`.
- Metadata resolution (`MetadataRPCProvider.ResolveMetadata`) counts replica
  responses (local + remote, including explicit not-found replies) and enforces
  `any` (1), `quorum` (strict majority), or `all` (every replica); shortfall
  returns `EIO` and `read quorum not met`. Vector-clock ordering, winner
  selection, repair, and delete-tombstone-safe resolution remain unchanged.
- Blob reads (`CASStore.openVerifiedBlob`) enforce the same policy using local
  presence plus verified survivor `Fetch` streams (hash re-derived), bounded to
  `any`/`quorum`/`all`; shortfall returns `EIO`. Default `any` skips all work.
- Wiring: `SetReadConsistency` on the metadata provider and `SetReadQuorum` on
  CASStore from config; server startup configures both.
- EC read-quorum hook: the policy's `quorum` threshold is a strict majority of
  the observed participant set, which an EC K-shard participant list can reuse.
- Docs/OpenSpec/ADR/blog and tests cover modes, partial failure, stale survivor
  rejection, invalid config, and default unchanged behavior.

## Non-Goals

- No per-request header/context override in this pass (cluster policy is the
  first bounded step; the setter is per-provider for future per-op use).
- No new dependency, no write-path/durability change, no tombstone resurrection.
