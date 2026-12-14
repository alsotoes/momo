---
title: "FUSE Writes Should Not Have to Fit in RAM"
date: "2026-12-11T06:12:01Z"
draft: false
post_type: architecture
tags:
  - momofs
  - performance
  - storage
categories:
  - momofs
summary: "The FUSE filesystem read an entire file into memory before hashing it, so a large write needed a large heap and a separate 1 GiB cap. Writes now spool to disk while hashing, then store from the spool, and the mount follows the cluster's object limit."
artifacts:
  - {type: spec, path: openspec/changes/fuse-streaming-v1}
  - {type: adr, path: docs/adr/0126-fuse-streaming-v1.md}
  - {type: issue, id: "1414"}
related: ["087-cleanup-should-follow-its-own-policy", "089-native-deadlines-that-respect-progress"]
difficulty: "intermediate"
pattern: "stream-through-spool"
teaches:
  - "Why hashing and storing need not require an in-memory object"
  - "How a disk spool bounds memory without changing content addressing"
  - "Why spool cleanup is part of the write contract"
---

The FUSE create path was simple: read the whole file into memory, hash it,
store it. Simple also meant a large write needed a heap large enough for the
file, and the filesystem carried its own 1 GiB cap because anything bigger
could exhaust the process.

## Hash while writing, store from disk

The write now streams into a private temporary file while a SHA-256 hasher sees
the same bytes:

1. create a spool file in `<daemon.data>/fuse-spool`;
2. copy the input through `io.MultiWriter(spool, hasher)`, capped at
   `max_object_size + 1`;
3. reject over-limit input with `EFBIG`;
4. rewind the spool and pass it to the content-addressed store;
5. remove the spool on every return path.

Peak memory is a buffer, not the object. The content hash is still computed over
the plaintext bytes, so deduplication, manifests, scrubbing, and rebuild see
exactly the same object identity.

## The mount follows the cluster

The separate FUSE default existed only because the write path buffered. With
streaming, `runFuseMount` passes `[storage] max_object_size` and a spool
directory under the node's data path. A programmatic `momofs.New` still has a
safe 1 GiB default, but a mounted filesystem is no longer limited below the
storage policy.

## Cleanup is part of the contract

- Success: remove the spool after the store accepts it.
- Read or store error: remove it immediately.
- Crash: the next mount sweeps spool files older than 24 hours in the configured
  directory. The sweep only touches the spool prefix/suffix and leaves younger
  files alone.

## Costs

A write temporarily needs disk for both the spool and the stored blob. That is a
deliberate trade: disk is cheaper and safer to exhaust than heap, and the error
is a clean `ENOSPC`/write failure instead of an out-of-memory kill. Large writes
still hold the filesystem lock for the duration, as they did before.

## Verification

- Spool directory is empty after a successful create.
- Over-limit and read-error paths leave no spool behind.
- Stale sweep removes old spool files and keeps fresh ones and unrelated files.
- Existing momofs round-trip, manifest, rename, and FUSE suites pass unchanged.

## Failure modes

- **Spool directory on a full disk** fails the write early with a storage error;
  monitor free space where the spool lives.
- **A very slow write** can hold a spool for a long time. The 24-hour sweep is
  intentionally conservative to avoid deleting active streams.
- **Shared temp default** for programmatic users is left to the OS; production
  mounts use the node data directory and get the sweep.

## References / Dig deeper

- Spec: `openspec/changes/fuse-streaming-v1/`
- ADR: `docs/adr/0126-fuse-streaming-v1.md`
- Issue: [#1414](https://github.com/alsotoes/momo/issues/1414)
- Code: `src/momofs/momofs.go`, `src/momo.go`
