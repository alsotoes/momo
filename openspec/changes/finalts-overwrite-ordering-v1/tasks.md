# Tasks — Authoritative finalTs Ordering on Overwrites

## Code
- [x] Add optional `TimestampedStore` capability and `CASStore.PutWithTimestamp`.
- [x] Check stored `bucketModTimes` under the store lock before blob storage; ignore stale positive timestamps after draining content.
- [x] Record positive `finalTs` as authoritative modtime; keep zero/legacy behavior.
- [x] Propagate `finalTs` from server dedup and streaming writes; treat stale writes as handled and skip S3/quorum side effects.
- [x] Keep legacy `Store.Put` / `PutWithMetadata` and non-capable stores compatible.

## Tests
- [x] Storage newer/stale/zero-timestamp/content-drain/concurrent final-order tests.
- [x] Server getFileWithTimestamp and storeLocally finalTs propagation/stale tests.
- [x] `-race` on storage and server.

## Docs
- [x] Update storage architecture docs with authoritative overwrite ordering.
- [x] ADR synced (`make adr-sync`).
- [x] Blog post per Rule 76 and `make blog-check`.
