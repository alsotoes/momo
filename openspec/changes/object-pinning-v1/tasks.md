# Tasks — GC Pinning Reconciled with Object Lock

## Code
- [ ] Ratify pin data model/API scope and Object Lock precedence in code seams; ensure locked versions refuse bypass.
- [ ] Add bounded pin/unpin metadata with authorization, expiry, audit, and replication/restart persistence.
- [ ] Update GC/delete/scrub/rebuild/rebalance paths to respect pin state without weakening lock semantics.
- [ ] Add quota accounting and maintenance expiry/orphan reconciliation; metrics/health.

## Tests
- [ ] Pin survives refcount-zero GC, restart, replication, scrub/rebuild; unpin releases.
- [ ] Object Lock/legal-hold precedence and unauthorized-operation tests.
- [ ] Expiry/orphan/quota/audit tests; `-race`, `goleak.VerifyNone(t)` if background maintenance.

## Docs
- [ ] Update `docs/ARCHITECTURE.md` §4k/§4l, `docs/GUIDES/CONFIGURATION.md`, `conf/momo.conf`, `docs/momofs/LIMITATIONS.md`/`ROADMAP.md`.
- [ ] Mark old draft `openspec/changes/object-pinning-v1/spec.md` superseded by canonical spec.
- [ ] ADR synced (`make adr-sync`).
- [ ] Blog post per Rule 76 (or supersession note if design-only).
- [ ] `make blog-check` and `make adr-sync-check`.
