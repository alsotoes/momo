# No blog post: per-tenant encryption store wiring is incremental

`tenant-encryption-wiring-v1` (#1444) adds the explicit tenant-scoped encrypted
blob-store API and tests; it is security infrastructure without a user-facing
configuration surface yet (rotation/metadata binding continues in #1445).
Docs and spec capture semantics; no blog post.
