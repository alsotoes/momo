# 0196-lifecycle-abort-multipart-v1

## Status
Accepted

## Confidence
High

## Context
S3 clients express stale multipart cleanup per bucket with the lifecycle
`AbortIncompleteMultipartUpload` rule. Momo only had the daemon-wide
`[storage] multipart_upload_ttl`, and its lifecycle parser rejected a rule that
carried only this action.

## Decision
- Parse and round-trip the abort action: Lifecycle PUT SHALL accept `AbortIncompleteMultipartUpload` with `DaysAfterInitiation > 0` (other values fail `EINVAL`), alone or with other actions, and GET SHALL return it unchanged.
- Reaper applies the stricter deadline: An enabled abort rule whose prefix matches an upload SHALL expire it after `DaysAfterInitiation` days when that is stricter than the global `multipart_upload_ttl`; it SHALL never keep an upload longer than the global TTL. Global `0` still disables reaping entirely.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/113-abort-stale-multipart-per-bucket.md

## References
- Issue: #1639
- PR: #1680
- Spec: `openspec/changes/lifecycle-abort-multipart-v1/`
- Blog: docs/blog/posts/113-abort-stale-multipart-per-bucket.md

