# Configurable Max Object Size

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1413

Let operators store larger objects without rebuilding, with one enforced limit
across every surface and unchanged behavior for existing configurations.

## ADDED Requirements

### Requirement: Configurable Object Limit

The daemon SHALL read the object limit from `[storage] max_object_size` in
bytes, default 1 GiB, with a hard ceiling of 5 TiB.

#### Scenario: Raised limit
**Given** `max_object_size = 21474836480` (20 GiB)
**When** the daemon loads
**Then** native and S3 multipart uploads up to 20 GiB are accepted

### Requirement: S3 Semantics

The S3 gateway SHALL limit a single PUT to 5 GiB, a multipart part to 5 GiB,
and the assembled object to `max_object_size`.

#### Scenario: Oversized single PUT
**Given** a declared single-PUT length above 5 GiB
**When** the request arrives
**Then** it is refused with the S3 EntityTooLarge error

### Requirement: One Limit Everywhere

Storage backends, the S3 gateway, server metadata validation, and the client
pre-check SHALL consume the same resolved limit.

#### Scenario: Backend agreement
**Given** a limit of 20 GiB
**When** the server accepts a 10 GiB object
**Then** the storage backend also accepts it, and neither uses the old 1 GiB constant

### Requirement: FUSE Keeps a Memory-Safe Cap

FUSE SHALL keep a separate 1 GiB object cap, adjustable programmatically with
`momofs.WithMaxObjectSize`, and MUST NOT inherit the storage limit until its
write path streams (#1414).

#### Scenario: Large storage limit, FUSE default
**Given** `[storage] max_object_size = 1 TiB` and a default FUSE filesystem
**When** a FUSE write exceeds 1 GiB
**Then** it is refused instead of buffering the object in memory

### Requirement: Invalid Values Are Refused

The loader SHALL reject zero, negative, or above-ceiling values with an error
naming the key.

#### Scenario: Over the ceiling
**Given** `max_object_size` above 5 TiB
**When** the config loads
**Then** loading fails with EINVAL
