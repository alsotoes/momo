# Transparent Compression at Rest

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1426

Reduce stored bytes for compressible objects without changing the API, the
content hash, or the behavior of existing data.

## ADDED Requirements

### Requirement: Configurable Codec

The storage layer SHALL read `[storage] compression` (`none` or `gzip`,
default `none`), an optional level, and a minimum object size.

#### Scenario: Default
**Given** no compression keys
**When** an object is written
**Then** it is stored verbatim as today

#### Scenario: Gzip above threshold
**Given** `compression=gzip` and `compression_min_size=1024`
**When** a 1 MiB text object is written
**Then** the stored bytes are compressed

### Requirement: Transparent Read

Reads SHALL return the original plaintext for compressed and uncompressed
objects alike; existing blobs remain readable without migration.

#### Scenario: Legacy blob
**Given** an object written before compression was enabled
**When** it is read
**Then** it is returned unchanged

### Requirement: Integrity on Plaintext

Content addressing and verify-on-read SHALL operate on the plaintext SHA-256,
not the compressed bytes.

#### Scenario: Corrupted compressed blob
**Given** a compressed object whose payload is corrupted
**When** it is read with verification enabled
**Then** the read fails the plaintext hash check

### Requirement: Composition and Capabilities

Compression SHALL sit above encryption (outermost wrapper: plaintext ->
compress -> encrypt -> backend) and SHALL forward optional wrapped-store
capabilities used by durability and presence checks.

#### Scenario: Encrypted compressed backend
**Given** encryption at rest and compression enabled
**When** an object is stored
**Then** the bytes are compressed and then encrypted, and reads invert both

### Requirement: No Expansion

The wrapper SHALL store raw bytes when compression does not reduce size beyond
the header, so incompressible objects never grow materially.

#### Scenario: Random payload
**Given** a payload that does not compress
**When** it is written
**Then** it is stored raw rather than as a larger gzip stream

### Requirement: Invalid Values Refused

Unknown codecs, out-of-range levels, and non-positive thresholds SHALL fail at
load.

#### Scenario: Unknown codec
**Given** `compression=lz4`
**When** the config loads
**Then** loading fails with EINVAL
