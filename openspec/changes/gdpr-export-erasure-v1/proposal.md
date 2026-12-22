---
github_issue_id: 1461
github_issue_url: https://github.com/alsotoes/momo/issues/1461
github_issue_title: "feat(security): add portable export archives and verifiable tenant erasure"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, design, security, triage]
github_pr_id:
---
# Change: Portable Export Archives and Verifiable Tenant Erasure

**PR:** https://github.com/alsotoes/momo/pull/1532

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1461 (business brief)
- https://github.com/alsotoes/momo/issues/1444 (per-tenant encryption keys)
- https://github.com/alsotoes/momo/issues/1445 (rotation and secret providers)
- https://github.com/alsotoes/momo/issues/1441 (bucket snapshots)

## Why

GDPR portability (Article 20) and erasure (Article 17) need more than manual metadata backup or per-tenant keys. Momo has no portable object archive format and no coordinated erasure workflow across replicas, versions, backups, snapshots, object-lock/legal holds, and crypto-shredding evidence.

## What Changes

- A verified portable archive export/import for buckets/tenants: content-addressed entries with names, metadata, versions, and checksums; streaming and bounded.
- A tenant erasure workflow that removes/retires metadata, versions, tombstones, replicas, and eligible backups/snapshots; supports crypto-shredding via tenant key destruction when wired; refuses deletion of protected object-lock/legal-hold data; emits an auditable evidence report.
- CLI/API surface and docs/runbook; coordinates with #1441 snapshots and #1444/#1445 key lifecycle.

## Non-Goals

- Replacing metadata backup/PITR (#1457).
- Bypassing S3 Object Lock or legal holds.
- Building a general query/search API.

## Impact

- **Principles**: GDPR, Multi-Tenant, Customer-Transparent Complexity, security Sentinel.
- **Operations**: repeatable export/migration and evidence-producing erasure workflow.
- **Security**: keys/secrets never logged; protected data cannot be silently erased.
