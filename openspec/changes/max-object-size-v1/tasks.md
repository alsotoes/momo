# Tasks — Configurable Max Object Size

## Code
- [x] `common.ObjectLimits` with defaults and S3 ceilings (single PUT 5 GiB,
  part 5 GiB, object 5 TiB); `MaxFileSize` remains the default constant.
- [x] `[storage] max_object_size` parsing/validation (>0, <=5 TiB).
- [x] FUSE keeps a separate 1 GiB default, adjustable with `momofs.WithMaxObjectSize` (no config key until #1414).
- [x] Storage: `ConfigurationStorage.MaxObjectSize`; inject into raw and S3
  blob stores; replace constant caps; raw offset overflow uses the limit.
- [x] S3 communicator: `SetMaxObjectSize` capability; enforce declared length,
  MaxBytesReader, aws-chunked maxTotal, single-PUT/part/assembled ceilings; wire
  through `daemonRuntime.configureCommunicator`.
- [x] Server: metadata validation and list-entry validation use the resolved
  limit; metadata parser takes a limit parameter.
- [x] Client: upload pre-check uses the configured limit.
- [x] FUSE: uses `[momofs] max_object_size` only.

## Tests
- [x] Config defaults, override, zero/negative/over-ceiling rejection.
- [x] Server rejects above the configured limit (small override, not giant fixtures).
- [x] S3 single PUT >5 GiB declared length rejected; part >5 GiB rejected;
  multipart assembled over the configured max rejected.
- [x] Storage raw/s3 reject above the configured limit; raw overflow guard.
- [x] Client pre-check honours the configured limit.
- [x] FUSE refuses above its own cap while the storage cap is higher.

## Docs
- [x] `docs/GUIDES/CONFIGURATION.md`: both keys, per-surface effective max, FUSE warning.
- [x] `docs/ARCHITECTURE.md`: limits resolved once and injected.
- [x] ADR synced (`make adr-sync`) at implementation time.
- [x] Blog post per Rule 76 (or justified no-blog) at implementation time.
