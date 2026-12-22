# Pooled LocalBlobStore Write Buffer

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1558

Avoid per-Put 64 KiB buffer allocation in LocalBlobStore.

## ADDED Requirements

### Requirement: Pooled buffered writer

`LocalBlobStore.PutBlob` SHALL borrow a pooled 64 KiB `bufio.Writer`, reset it
to the temp file, and always return it to the pool reset to `io.Discard` on
success and copy/flush errors.

#### Scenario: Small object write

**Given** a 4 KiB payload and sync disabled
**When** PutBlob writes it
**Then** no 64 KiB buffer is allocated per call and data is written atomically
