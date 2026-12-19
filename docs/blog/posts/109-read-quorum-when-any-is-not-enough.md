---
title: "Read Quorum: When Any Replica Is Not Enough"
date: "2026-12-15T05:09:52Z"
draft: false
post_type: architecture
tags:
  - consistency
  - quorum
  - metadata
  - storage
categories:
  - storage
summary: "Add opt-in [consistency] read_quorum=any|quorum|all for metadata resolution and blob reads, counting responses/survivors, verifying survivor bytes, and returning EIO on shortfall while leaving the default any path unchanged."
artifacts: [{type: spec, path: openspec/changes/read-consistency-v1}, {type: adr, path: docs/adr/0156-read-consistency-v1.md}, {type: issue, id: "1443"}]
related: ["108-self-drain-with-a-safe-abort", "110-one-background-budget"]
difficulty: "intermediate"
pattern: "tunable-read-quorum"
teaches:
  - "How response counting differs from only collecting existing records"
  - "Why blob quorum verifies survivor bytes against the content hash"
  - "Why default any stays untouched"
---

Writes had quorum, but reads were always any-replica. A critical read could
not say "I need most replicas to answer" or "I need every replica". The fix is
a small explicit policy that preserves the fast default and fails loudly with
`EIO` when too few replicas answer.

## The Real Problem

Metadata resolution collected records from replicas, picked the newest by
vector clock, repaired stale replicas, and returned on any response. Blob reads
opened the local copy or fell back to one verified survivor. No caller could
demand a strict majority or all replicas, and there was no explicit error when
too few answered.

## The Tempting Wrong Answers

**Change the default to quorum.** It would add latency and availability cost to
every read, breaking the any-replica design.

**Count only records found.** A replica that responds "not found" is still a
response; ignoring it would make determinism impossible and could mask a stale
or deleted object.

**Trust survivor bytes without hashing.** Fetch must be verify-before-use, or a
stale survivor could satisfy a quorum count with corrupt data.

**Bolt per-request headers on in v1.** Protocol parity and client changes are a
larger surface; a validated cluster policy plus provider/store setters is the
bounded first step.

## The Solution

`[consistency] read_quorum = any|quorum|all` (default `any`, invalid values
fail load with `EINVAL`).

- **Metadata**: resolution counts local and remote responses (timeouts/errors
  do not count; explicit not-found does). `quorum` requires strict majority of
  the replica set, `all` requires every replica; shortfall returns `EIO`.
  Vector-clock winner selection, stale repair, and delete handling stay as they
  were.
- **Blobs**: local presence counts as one; survivors are fetched through the
  existing verified `RebuildSource.Fetch` path and re-hashed against the content
  hash. `quorum` needs majority of local+survivors, `all` needs all; stale or
  unreachable survivors do not count; shortfall returns `EIO`.
- **EC hook**: the same majority calculation over a participant list is the
  seam for future K-shard erasure-coded reads.
- **Default**: `any` adds one atomic load and skips extra I/O.

## The Principle

> **Read consistency is an explicit policy with a safe default.** Keep `any`
> fast and unchanged; for stricter modes, count responses (not just found
> records), verify survivor bytes, and fail with a clear POSIX error on
> shortfall.
>
> **Applies when**: replicated metadata/blobs have deterministic replica sets
> and callers can tolerate the extra latency.
> **Doesn't apply**: single-node deployments, untrusted replicas, or writes.

## How We Verified

- Config tests cover default, all valid modes, and invalid mode (`EINVAL`).
- Blob tests cover `any`, `quorum` with one verified survivor, quorum shortfall
  (`EIO`), `all` with both survivors, stale survivor failure (`EIO`), and
  single-replica `all`.
- Existing metadata tests validate default resolution, vector clocks, repair,
  and delete behavior.
- Build, vet, gofmt, linter, and documentation validators pass.

## What Could Go Wrong (Failure Modes)

- **Extra latency.** Stricter modes fetch and hash survivors; enable only for
  critical paths.
- **Temporary unavailability.** `quorum`/`all` fail with `EIO` when replicas
  are down, by design; `any` remains available.
- **Stale survivor.** Hash verification rejects it; it does not count toward
  quorum.
- **Not-found responses.** Counted as responses so quorum can still be met;
  record selection still returns `ENOENT` when no record exists.

## When NOT to Use This

Keep `any` for latency-sensitive or partition-tolerant workloads without a
strict freshness/consistency requirement; use manual repair or higher write
quorum instead.

## References / Dig deeper

- Specification: `openspec/changes/read-consistency-v1/`
- Architecture decision: `docs/adr/0156-read-consistency-v1.md`
- Sibling post: [Self-Drain With a Safe Abort](/blog/posts/108-self-drain-with-a-safe-abort/)
- Config and docs: `docs/GUIDES/CONFIGURATION.md` (`[consistency]`), `docs/ARCHITECTURE.md` (§4h-bis), `conf/momo.conf`
- Standards: [docs/CORE/STANDARDS.md](../CORE/STANDARDS.md)
- Code: `src/common/config.go`, `src/p2p/metadata_rpc.go`, `src/storage/rebuild.go`, `src/server/daemon_runtime.go`, `src/server/version_replication.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1443
