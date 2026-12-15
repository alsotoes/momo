---
github_issue_id: 1465
github_issue_url: https://github.com/alsotoes/momo/issues/1465
github_issue_title: "feat(metadata): add filtered metadata search and secondary indexes"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, design, triage]
github_pr_id:
---
# Change: Filtered Metadata Search and Secondary Indexes

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1465 (business brief)
- https://github.com/alsotoes/momo/issues/1452 (metadata shard splitting)
- https://github.com/alsotoes/momo/issues/1440 (metadata anti-entropy)

## Why

Listing today is prefix/pagination-based over local or scatter-gathered metadata; filtering by size, modification time, content type, tags, or user metadata requires scanning. Secondary indexes in BoltDB (materialized views, Scylla DB lesson) enable bounded metadata queries without full scans, forming the non-AI search foundation before any vector/semantic work.

## What Changes

- Define a bounded metadata search surface (CLI/API; S3 extension only where standard-compatible, otherwise explicit scope) supporting path prefix, bucket/tenant, size range, modified-time range, content-type, tags, and user-metadata filters with cursor pagination.
- Maintain transactional BoltDB secondary indexes for ratified indexed fields, with rebuild/repair after restore and bounded growth/quota.
- Distributed query execution through metadata shard owners/scatter-gather with deadlines, partial-failure semantics, and tenant/ACL filtering.
- Document supported filter matrix and explicit `501`/unsupported errors; no arbitrary regex/full-text/vector search in v1.

## Non-Goals

- Vector embeddings, semantic search, OCR, content classification (`docs/momofs/AI_SEARCH.md` design only).
- General SQL/query language or unbounded scans.

## Impact

- **Principles**: Fast Search, Multi-Tenant, Customer-Transparent Complexity, Cloud Ready.
- **Operations**: bounded filter queries with predictable latency and tenant isolation.
- **Storage**: extra BoltDB indexes with transactional maintenance/rebuild.
