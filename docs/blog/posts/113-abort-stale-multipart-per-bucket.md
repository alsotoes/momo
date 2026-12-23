---
title: "One TTL Per Bucket: Honouring AbortIncompleteMultipartUpload"
date: "2026-12-23T16:44:00Z"
draft: false
post_type: architecture
tags:
  - s3
  - lifecycle
  - multipart
categories:
  - s3
summary: "Parse and honour the S3 lifecycle AbortIncompleteMultipartUpload action in the multipart reaper: per-bucket prefix-scoped deadlines, stricter-deadline-wins against the global TTL, and a fail-open resolver seam."
artifacts: [{type: spec, path: openspec/changes/lifecycle-abort-multipart-v1}, {type: issue, id: "1639"}]
related: ["009-s3-multipart-and-breadth", "033-s3-501-discipline-bucket-config", "112-lease-timeout-tells-the-truth", "114-snapshot-routes-where-the-client-is"]
difficulty: "intermediate"
pattern: "global-safety-net-plus-per-bucket-policy"
teaches:
  - "How the S3 abort rule maps onto an in-process upload table"
  - "Why the stricter of two deadlines is the only safe merge"
  - "Why the resolver seam fails open to the global TTL"
---

Momo had two things that almost met. A daemon-wide `[storage] multipart_upload_ttl`
sweeps abandoned multipart uploads out of the in-process `uploads` table, and an
S3 lifecycle parser that accepted Expiration and Transition rules but rejected a
rule carrying only `AbortIncompleteMultipartUpload` as having "no action". S3
clients use that third action to say *abort stale unfinished uploads for these
keys after N days* — per bucket, per prefix.

## Mapping the Rule Onto the Session Table

A multipart upload is not an object, so the lifecycle worker that walks the
namespace has nothing to match. The rule has to reach the reaper, and the
reaper holds each session's `bucket`, `key` and `createdAt`. That is everything
the rule needs: `LifecycleConfig.AbortIncompleteDaysFor(key)` returns the first
Enabled rule with an abort action whose prefix matches the upload's key — the
same first-match-wins order the object lifecycle uses.

The XML side mirrors the object actions: `DaysAfterInitiation` must be positive
(`EINVAL` otherwise), and the "rule has no action" check now accepts a rule
that carries only the abort action.

## Stricter Deadline Wins

Two deadlines can apply to one upload: the global `multipart_upload_ttl` (a
disk-safety net) and a bucket's abort rule (client intent). Merging them with
`min` would be wrong in both directions if misread: the question is *which
cutoff is closer to now* — the shorter permitted age. A 3-day rule against a
30-day global TTL expires matching uploads at 3 days. A 10-day rule against a
24h global TTL still expires at 24h — the safety net is never pushed back.
With no matching rule, or the global TTL set to `0`, behavior is unchanged: `0`
still disables reaping entirely.

## The Resolver Seam Fails Open

The reaper lives in `transport` and the lifecycle config lives in `storage`;
the same package boundary as the spill-root override, so the daemon installs a
resolver with `SetMultipartLifecycleResolver` — a `(bucket, key) -> (days, ok)`
closure over the store's `BucketLifecycle`. When the lookup errors or the
store is not a `CASStore`, the resolver reports "no match" and the global TTL
stays in charge. Failing open to the safety net is the right direction: a
broken lifecycle read must never disable multipart cleanup.

## What Did Not Change

Manifest-based restart recovery rebuilds sessions with their original
`createdAt`, so a recovered upload is aborted on the same schedule as a live
one. Orphan spill-directory cleanup still uses the global cutoff — an unknown
session has no bucket to look a rule up by. And a versioned bucket needs no
delete marker here: aborting a multipart upload is not deleting an object.

The lesson: when a daemon already has a global safety net, a per-tenant policy
should narrow it, never widen it, and the merge rule belongs in one line with a
test that pins both directions.

## References / Dig deeper

- Specification: `openspec/changes/lifecycle-abort-multipart-v1/`
- Sibling posts: [S3 Multipart and Breadth](/blog/posts/009-s3-multipart-and-breadth/), [S3 501 Discipline](/blog/posts/033-s3-501-discipline-bucket-config/), [The Config Key That Finally Tells the Truth](/blog/posts/112-lease-timeout-tells-the-truth/)
- Docs: `docs/ARCHITECTURE.md` (Incomplete Upload Expiry), `docs/REFERENCE/COMPATIBILITY.md` (lifecycle row)
- Code: `src/storage/lifecycle.go` (`AbortIncompleteDaysFor`), `src/transport/s3_lifecycle.go`, `src/transport/s3_multipart_reaper.go`, `src/server/background_maintenance.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1639
