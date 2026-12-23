---
title: "Snapshots Where the Client Already Is: Bucket Snapshot Routes"
date: "2026-12-23T17:05:00Z"
draft: false
post_type: architecture
tags:
  - s3
  - snapshots
  - pitr
categories:
  - s3
summary: "Expose metadata-only snapshot create/list/restore/delete through S3 bucket subresources, mapping the gateway's single virtual bucket onto the whole-store metadata snapshot API and returning honest 404s and 501s."
artifacts: [{type: spec, path: openspec/changes/snapshot-routes-v1}, {type: issue, id: "1578"}]
related: ["113-abort-stale-multipart-per-bucket", "033-s3-501-discipline-bucket-config", "112-lease-timeout-tells-the-truth", "115-pins-you-can-reach"]
difficulty: "intermediate"
pattern: "storage-api-behind-subresource-routes"
teaches:
  - "Why a virtual bucket maps onto whole-store metadata snapshots"
  - "How consumer-side capability interfaces keep the gateway decoupled"
  - "Why every unknown id is a 404, never a silent fall-through"
---

Storage shipped metadata-only snapshots twice: per-bucket snapshots in #1441 and
whole-store snapshots with verification and scheduled retention in #1457. Both
were Go APIs on `CASStore`. An S3 client could not reach them at all. This is
the story of the HTTP surface, and the one design question that had to be
answered before a line of routing code could be written.

## Which Snapshot Is a Bucket Snapshot?

The per-bucket API snapshots names under `bucket/`. The S3 gateway, however, has
one configured bucket and stores objects under their bare key — there is no
`bucket/` prefix in the namespace. Calling `CreateBucketSnapshot("photos")`
would have captured nothing for every object a gateway client ever wrote.

The gateway's single configured bucket *is* the daemon namespace. So the bucket
snapshot route maps onto the whole-store metadata snapshot API:
`CreateMetadataSnapshot`, `ListMetadataSnapshots`, `RestoreMetadataSnapshot`,
`DeleteMetadataSnapshot`. That is a superset — a snapshot captures the entire
namespace, which on a single-bucket gateway is exactly the bucket — and it
means restore puts every object back, not an empty set. The documentation says
this in one sentence instead of pretending the two namespaces differ.

## Four Subresources, One Capability

The gateway wires storage capabilities with consumer-side interfaces asserted in
`SetStore`: `VersioningStore`, `LifecycleStore`, `NotificationStore`,
`ObjectLockStore`. A fifth, `SnapshotStore`, follows the same rule, so a test
mock without snapshot methods automatically answers `501 NotImplemented` on
every snapshot route — the honest-501 discipline from post 033, applied to a
momo extension.

- `PUT /{bucket}?snapshot` → create, returns `<CreateSnapshotResult>` with the
  generated id, creation time and object count.
- `GET /{bucket}?snapshots` → `<ListSnapshotsResult>` with every snapshot.
- `POST /{bucket}?snapshot-restore&snapshot-id=…` →
  `<RestoreSnapshotResult><Restored>N</Restored></RestoreSnapshotResult>`.
- `DELETE /{bucket}?snapshot&snapshot-id=…` → `204 No Content`.

## Errors First

Two errors matter more than the happy path. A snapshot id that is absent from
the query string is the client's mistake: `400 InvalidArgument`. A snapshot id
that does not exist — or exists only for a different bucket — is
`404 NoSuchSnapshot`. A storage `EINVAL` or `EFBIG` (the 10 000-object bound)
maps to `400`; anything else is a `500`. Every mutation writes an audit line
with the sanitized id, because restore rewrites namespace metadata and that is
worth a record.

## What Restore Does and Does Not Do

Restore is namespace reconciliation, not a blob operation: it deletes names
newer than the snapshot, restores the snapshot's records and clears tombstones
for them. Immutable CAS blobs are never copied or touched. On a versioned
bucket the restore repoints the live namespace without writing new version
records — that boundary is documented rather than papered over, because a
version-aware restore is a different feature.

The lesson generalizes: when an API name and a storage name disagree about
namespaces, resolve it in one place, write the mapping down, and let the tests
prove the namespace that actually got snapshotted.

## References / Dig deeper

- Specification: `openspec/changes/snapshot-routes-v1/`
- Sibling posts: [Abort Stale Multipart Per Bucket](/blog/posts/113-abort-stale-multipart-per-bucket/), [S3 501 Discipline](/blog/posts/033-s3-501-discipline-bucket-config/), [The Config Key That Finally Tells the Truth](/blog/posts/112-lease-timeout-tells-the-truth/)
- Docs: `docs/ARCHITECTURE.md` (Per-Bucket Metadata Snapshots), `docs/REFERENCE/COMPATIBILITY.md` (Bucket snapshots row)
- Code: `src/transport/s3_snapshots.go`, `src/transport/s3_communicator.go`, `src/storage/bucket_snapshot.go`
- Tracking issues: https://github.com/alsotoes/momo/issues/1578, https://github.com/alsotoes/momo/issues/1441, https://github.com/alsotoes/momo/issues/1457
