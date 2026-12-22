---
github_issue_id: 1464
github_issue_url: https://github.com/alsotoes/momo/issues/1464
github_issue_title: "feat(storage): define GC pinning and reconcile the object-pinning draft with Object Lock"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, design, security, triage]
github_pr_id:
---
# Change: GC Pinning Reconciled with Object Lock

**PR:** https://github.com/alsotoes/momo/pull/1511

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1464 (business brief)
- https://github.com/alsotoes/momo/issues/1441 (bucket snapshots)
- https://github.com/alsotoes/momo/issues/1461 (export/erasure)

## Why

The original `object-pinning-v1` draft mentors a `Pinned` flag to protect blobs from GC, using legal hold as a motivation. R10 Object Lock now provides WORM/retention/legal-hold semantics for S3 versions. Keeping both uncoordinated would duplicate compliance semantics and risk bypassing locks. However, GC pinning remains useful for internal/system blobs, cache-warm pinning, and deployments that need deletion protection outside versioned S3 locking.

## What Changes

- Ratify the boundary: S3 Object Lock/legal hold remains the authority for WORM/locked versions; GC pinning is an explicit storage-lifetime protection for blobs/namespaces (system/internal or configured pin APIs), and MUST NOT weaken Object Lock.
- Define a bounded pin record/API with authorization, optional expiry, audit, quota accounting, and GC skip semantics; pin state is replicated with object metadata and survives restart.
- Interaction rules for versioning/tombstones, delete (refuse or report while pinned), scrub/rebuild/rebalance (pinned blobs remain replicated/movable), and bucket/tenant pin scope.
- Default unpinned; existing objects unchanged. Document the old spec as superseded/reconciled.

## Non-Goals

- Redefining or bypassing Object Lock, COMPLIANCE retention, or legal hold.
- Pinning as a substitute for replication/backups.

## Impact

- **Principles**: Self-Healing/GC safety, GDPR/compliance, Multi-Tenant, Customer-Transparent Complexity.
- **Operations**: operators/policy can protect critical blobs from GC with auditable lifecycle.
- **Compatibility**: opt-in; legacy objects unpinned; no API break.
