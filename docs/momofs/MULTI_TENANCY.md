# Multi-Tenancy

> Updated 2026-12-15 to match the implemented R8 tenancy layer. Tenancy is an
> S3-gateway boundary; native TCP/QUIC clients authenticate with the cluster
> token and carry no tenant identity (`docs/ARCHITECTURE.md` §4l).

## 5.1 Implemented State

- **Tenants**: declarative `[tenants]` + `[tenant.<id>]` entries seeded into
  `tenant_meta` at bootstrap; each tenant has an ID, auth token, master-key ID,
  and optional `quota_bytes` / `quota_objects`.
- **Identity**: S3 requests resolve tenant from Bearer token or SigV4 access
  key; tenant `auth_token` is a first-class credential bound during handshake.
- **ACLs**: bucket/object ACLs in the `acl` bucket, default-deny with explicit
  `!` denies, tri-state object→bucket evaluation, admin bypass; every S3 handler
  checks authorization before touching the store.
- **Quotas**: `tenant_usage` bytes/logical-object accounting checked and updated
  atomically before payload ingest; overwrites pay delta; deletes release;
  refusals map to 403 `QuotaExceeded`.
- **Audit**: hash-chained `audit_log` with tenant/resource/outcome/request-id
  records, immutable append + retention pruning with chain anchor, denial
  sampling counters/metrics.
- **Tenant config knobs**: optional quotas; replication policy overrides and
  per-tenant encryption remain future work (#1444, #1445).

## 5.2 Remaining Work

- Wire per-tenant at-rest encryption keys into the read/write path (#1444) and
  rotation/external secret providers (#1445).
- Expose additional S3 bucket policy/ACL APIs honestly or keep clean `501`
  responses where unsupported; native protocol tenant identity remains a
  documented boundary.
- Portable tenant export and verifiable erasure/crypto-shredding workflow
  (#1461).
