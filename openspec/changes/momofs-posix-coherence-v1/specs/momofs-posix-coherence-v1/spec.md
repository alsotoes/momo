# MomoFS POSIX Coherence — Byte-Range Writes, mmap, and Distributed Locks

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1458

Make the FUSE filesystem safe for concurrent POSIX-style writers and readers over content-addressed storage.

## ADDED Requirements

### Requirement: Byte-Range Writes

MomoFS SHALL support concurrent byte-range writes and mmap-backed updates with deterministic conflict semantics and correct persistence on Flush/fsync.

#### Scenario: Non-overlapping concurrent writes
**Given** two handles write different byte ranges of the same file
**When** both Flush successfully
**Then** the resulting file contains both ranges without losing either write

#### Scenario: Overlapping write conflict
**Given** two concurrent writers update overlapping ranges
**When** one Flush commits
**Then** the conflict follows the documented last-writer or explicit-error policy without corrupting the blob

### Requirement: mmap Correctness

Mapped reads/writes SHALL reflect the documented coherence rules and SHALL NOT expose unmaterialized data after crash/remount.

#### Scenario: mmap write persisted
**Given** a mapped file modified in memory
**When** the mapping is flushed and the filesystem remounted
**Then** readers observe the flushed bytes and a valid content hash

### Requirement: POSIX Advisory Locks

The filesystem SHALL provide shared/exclusive advisory locks with bounded lease/lifetime semantics and safe behavior across local handles and coordinated nodes.

#### Scenario: Exclusive lock blocks shared lock
**Given** a writer holds an exclusive lock on a file
**When** another handle requests a shared lock
**Then** it blocks or returns the documented conflict error until release/expiry

#### Scenario: Lock expiry after crash
**Given** a holder disappears without releasing its lock
**When** the lease expires
**Then** another waiter can acquire the lock without manual cleanup

### Requirement: Scrub and GC Coexistence

Live FUSE files and in-flight writes SHALL NOT be reclaimed or quarantined while a handle still references them; rebuild/scrub SHALL continue safely.

#### Scenario: GC during open write
**Given** an open file handle with unflushed writes
**When** CAS GC runs
**Then** the referenced live content is not deleted and Flush succeeds

#### Scenario: Quarantine during read
**Given** a blob is quarantined by scrub while a reader opens it
**When** the reader falls back to a verified survivor
**Then** the FUSE read succeeds with verified bytes or returns a mapped POSIX error when exhausted
