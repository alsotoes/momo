# Tasks — Peer-Hop Contextual Mode and Observation Guards

## Code
- [x] Gate `contextualMode` on `!comm.IsPeer()` in `daemon_runtime.go` `ingest`.
- [x] Gate `observeDataPath` on `j.comm == nil || !j.comm.IsPeer()` in `job.finalize`.
- [x] Align `RecordUploadFeedback` with the `NodeLocalObservation` policy.

## Tests
- [x] Peer-forwarded Chain ignores size-bucket Splay preference; non-peer still routes.
- [x] Peer-hop finalize records no observation; non-peer/nil comm records.
- [x] Non-controller feedback recorded when NodeLocalObservation=true, dropped when false.
- [x] Race and full suite on touched packages.

## Docs
- [x] Update docs/comments and ADAPTIVE_GAPS; ADR synced and blog post per Rule 76.
