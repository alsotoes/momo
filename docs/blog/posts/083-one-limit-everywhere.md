---
title: "One Limit Everywhere"
date: "2026-12-11T06:11:51Z"
draft: false
post_type: architecture
tags:
  - bolt
  - sentinel
  - configuration
  - storage
  - s3
categories:
  - storage
summary: "A size limit enforced in four places is four limits waiting to disagree. Momo now resolves one object limit from config and injects it into the server, the S3 gateway, the storage backends, and the client — with S3's ceilings for single PUT and parts, and a deliberately separate, smaller FUSE cap."
artifacts:
  - {type: spec, path: openspec/changes/max-object-size-v1}
  - {type: adr, path: docs/adr/0120-max-object-size-v1.md}
  - {type: issue, id: "1413"}
related: ["082-timeouts-are-not-universal", "084-admission-does-not-know-your-hardware"]
difficulty: "intermediate"
pattern: "config-with-defaults"
teaches:
  - "Why a size cap must be resolved once and injected"
  - "How S3's 5 GiB single-PUT and 5 TiB object ceilings shape a limit"
  - "Why FUSE keeps a smaller cap until it streams"
---

The 1 GiB object limit was a constant. Four places enforced it
independently: the server's metadata check, the S3 gateway's body reader, the
storage backends, and the client's pre-check. Raise one and the others still
say no. Raise all four by editing code, and every future backend repeats the
mistake.

## Resolve once, inject everywhere

The limit is now configuration, and one resolver owns its meaning:

```go
limits := common.ResolveObjectLimits(cfg.Storage.MaxObjectSize)
```

`ObjectLimits` carries three numbers, because S3 does:

- `MaxObject` — the configured object ceiling, default 1 GiB, capped at 5 TiB.
- `MaxSinglePut` — never above 5 GiB.
- `MaxPart` — never above 5 GiB.

A single PUT above 5 GiB is refused with `EntityTooLarge`; the client is

expected to use multipart. A multipart object up to the configured ceiling is
allowed, and the assembled size is checked before any bytes are hashed or
stored. The server passes the same value to the S3 communicator through a
small `SetMaxObjectSize` capability, so the gateway and the store cannot drift.

## Why not one number for FUSE

`momofs` reads the whole object into memory before hashing it. Handing that
path a 5 TiB ceiling is an OOM waiting for a large file. FUSE therefore keeps
a separate 1 GiB default, adjustable programmatically with
`momofs.WithMaxObjectSize`, until its write path streams (#1414). The split is
honest: the storage limit is what the cluster can persist; the FUSE limit is
what one process can buffer.

## The raw backend detail

The raw block-device allocator guards against overflowing its `int64` offset:

```go
if offset > math.MaxInt64 - r.maxObjectSize { ... }
```

That guard used the old constant. With a configurable limit it must use the
configured one, or a large enough object could pass the check the arithmetic
was written to prevent.

## Defaults are still the contract

No key means 1 GiB, single PUT 1 GiB, parts 1 GiB — byte-for-byte the old
behavior. Existing configs do not change. Zero or values above 5 TiB fail at
load, naming the key.

## Verification

- Resolver tests pin defaults, the ceiling clamp, and the small-object case.
- Config tests cover default, override, and rejection of zero/negative/over-ceiling.
- Transport tests prove the declared-length bound uses the resolved limit.
- Storage tests prove the raw and S3 stores take the configured cap; the raw
  store refuses an oversize blob with `EFBIG`.
- FUSE tests prove `WithMaxObjectSize` refuses above its own cap.
- The list decoder refuses entries above the resolved limit, so a raised cap
  does not break listing.
- Full suite, `-race`, vet, and lint stay green; defaults keep the old tests.

## Failure modes

- **Old clients still cap at 1 GiB.** The server accepts more, but a client
  that predates the change refuses to send it. Upgrade clients to use the new
  ceiling; there is no wire-format change.
- **Very small single-PUT ceilings are relative to the object limit.** With a
  2 MiB object limit, single PUT and parts are 2 MiB, not 5 GiB.
- **FUSE does not follow the storage limit.** That is intentional until #1414.

## References / Dig deeper

- Spec: `openspec/changes/max-object-size-v1/`
- ADR: `docs/adr/0120-max-object-size-v1.md`
- Issue: [#1413](https://github.com/alsotoes/momo/issues/1413)
- Follow-up: [#1414](https://github.com/alsotoes/momo/issues/1414)
- Code: `src/common/limits.go`, `src/storage/raw_blobstore.go`,
  `src/transport/s3_communicator.go`, `src/server/daemon_runtime.go`
- Standards: `docs/CORE/STANDARDS.md`
