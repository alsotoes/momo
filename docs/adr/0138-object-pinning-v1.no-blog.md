# No blog post: GC pinning API is storage-internal

No standalone blog post for `object-pinning-v1` (#1464): the change is a
bounded storage-internal GC pin API (plus Object Lock boundary reconciliation)
not exposed to S3/native clients. The architecture section and reference docs
cover operator semantics; blog publication can follow if an admin API surface
is added later.
