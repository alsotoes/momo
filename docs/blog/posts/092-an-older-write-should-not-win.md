---
title: "An Older Write Should Not Win Just Because It Arrived Late"
date: "2026-12-16T05:24:19Z"
draft: false
post_type: architecture
tags:
  - storage
  - replication
  - durability
  - bolt
categories:
  - storage
summary: "Mixed replication modes can deliver an older write after a newer one. Recording the stored modtime and ignoring stale handshake timestamps stops a delayed upload from silently replacing newer object metadata."
artifacts: [{type: spec, path: openspec/changes/finalts-overwrite-ordering-v1}, {type: adr, path: docs/adr/0140-finalts-overwrite-ordering-v1.md}, {type: issue, id: "1473"}]
related: ["091-measuring-replication-order-in-the-right-units", "075-dynamic-replication-order", "093-warn-before-you-rewire", "097-why-not-two-phase-commit"]
difficulty: "intermediate"
pattern: "authoritative-timestamp-lww"
teaches:
  - "Why content addressing does not protect namespace metadata from out-of-order writes"
  - "How to add last-write-wins ordering through an optional store capability without breaking legacy callers"
  - "Why stale writes must still drain the stream before returning"
---

A content-addressed store deduplicates blob bytes by hash, which makes people
assume concurrent writes are naturally safe. The bytes are safe; the name-to-hash
mapping is not. Two writers overwriting the same object with different content
produce two blobs, and whichever metadata transaction runs last decides what the
name points to. Under mixed replication modes, that transaction order is not the
client order.

## The Real Problem

During a live switch between `Chain` replication (sequential hops) and
`PrimarySplay` (parallel client writes), an older request can sit in a network
buffer or forwarding queue long enough for a newer request to reach a secondary
replica first. When the older request finally arrives, the storage layer did two
unhelpful things:

- It recorded `bucketModTimes` with `time.Now().UnixNano()`, discarding the
  authoritative handshake timestamp (`finalTs`) that the cluster already agreed
  on.
- It overwrote namespace, object reference count, paths, and tombstones
  unconditionally, so the late arrival won and the newer object disappeared.

The window is small but real, and the failure is silent. A delayed write can
resurrect an old value or undo a concurrent update long after the client that
sent it moved on.

## Why obvious solutions failed

The first instinct was to add a timestamp parameter to the `Store` interface.
That is a wide change: every test mock, factory, and storage consumer would
have to implement it, and legacy zero-timestamp callers would need a special
rule anyway. We kept the main interface stable and added a small optional
capability, `TimestampedStore`. Stores that can order writes implement it; old
stores keep the legacy `Put` path.

The second trap was returning immediately when a stale write is detected. The
server wraps the incoming connection in a `TeeReader` to hash the payload as it
streams into storage. If storage skips reading, the hash is computed over zero
bytes, the server's digest check sees a mismatch, and it deletes the object it
just carefully preserved. A stale write still has to drain its input.

A third idea was to turn ordering into a configuration toggle by default. We
did not need one: `finalTs <= 0` already distinguishes legacy callers. Server
uploads always carry a handshake timestamp; direct store callers keep the old
unconditional behavior without a new key.

## The solution: record the authoritative time, ignore stale arrivals

The storage path now records a positive `finalTs` as the stored modtime instead
of wall-clock time, and checks the stored modtime under the same mutation lock
before touching blobs or metadata:

```go
// Under s.mu: serialized with all other writes, so the comparison and the
// metadata update cannot interleave.
if writeTs > 0 {
	existingTs, exists, _ := s.existingModTime(name)
	if exists && writeTs < existingTs {
		// Still consume the stream: callers hash while reading.
		if content != nil {
			_, _ = io.Copy(io.Discard, content)
		}
		return false, nil // applied=false: caller skips side effects
	}
}

modTime := time.Now().UnixNano()
if writeTs > 0 {
	modTime = writeTs
}
```

Because the check happens before `PutBlob`, a stale write does not even leave
an orphan blob behind. Because it happens before the metadata transaction, it
does not bump the object refcount or publish stale S3 metadata.

On the server side, `getFileWithTimestamp` and the dedup metadata update call
the optional capability when it exists. When storage reports `applied=false`,
the server treats the upload as handled, releases any quota reservation, and
skips metadata quorum publication and S3 side effects. Legacy tests and stores
without the capability fall back to the old behavior.

> **Pattern: Authoritative Timestamp Last-Write-Wins**
> Store the cluster-agreed timestamp, compare it under the same lock as the
> metadata mutation, and drain stale input before returning.
> **Applies when**: multiple replication paths or retries can deliver writes
> for the same name out of order, and a handshake carries an authoritative time.
> **Doesn't apply**: operations without a trustworthy timestamp (those keep
> legacy behavior) or blob-only dedup where names are immutable.

## Verification

- Storage tests cover newer applied, stale ignored, legacy zero-timestamp
  overwrite, stale content draining, and concurrent newer/older writes always
  ending at the newer value.
- Server tests cover `getFileWithTimestamp` and `storeLocally` propagating
  `finalTs` and ignoring a delayed stale upload while skipping side effects.
- The full storage/server suites, race detection, vet, gofmt, and lint pass.

## Failure modes and boundaries

- A stale write is ignored, not rejected with an error: the newer value already
  wins and the client's late write needs no correction. The stream is drained
  so connection handling and hash verification stay intact.
- Comparison is strict `<`; equal timestamps apply like legacy writes. Clock
  skew still matters: `finalTs` comes from the handshake origin, so nodes with
  badly skewed clocks can skew ordering; clock-skew observability is tracked by
  #1447.
- Metadata quorum publication still uses vector clocks on metadata RPC paths;
  this change orders the local storage overwrite path that surfaced in #1473.

## When NOT to use this pattern

Do not apply timestamp ordering to operations that have no trusted timestamp or
to deletes without an agreed tombstone timestamp: a zero timestamp would either
block legitimate writes or overwrite newer data. Also do not skip consuming the
input stream when ignoring a stale write; the stream and checksum pipeline
depend on it.

## References / Dig deeper

- Spec: `openspec/changes/finalts-overwrite-ordering-v1/`
- ADR: `docs/adr/0140-finalts-overwrite-ordering-v1.md`
- Issue: [#1473](https://github.com/alsotoes/momo/issues/1473)
- Related: [#1425](https://github.com/alsotoes/momo/issues/1425),
  [#1146](https://github.com/alsotoes/momo/issues/1146)
- Standards: [docs/CORE/STANDARDS.md](../../CORE/STANDARDS.md)
