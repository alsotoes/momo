# Snapshot S3 Routes

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1578

Expose the metadata-only snapshot operations through the S3 gateway's bucket
subresources with clear POSIX-mapped errors.

## ADDED Requirements

### Requirement: Snapshot routes

The gateway SHALL provide `PUT /{bucket}?snapshot`, `GET /{bucket}?snapshots`,
`POST /{bucket}?snapshot-restore&snapshot-id=…` and
`DELETE /{bucket}?snapshot&snapshot-id=…` when the store implements the
snapshot capability, and `501 NotImplemented` otherwise.

#### Scenario: Round trip

**Given** a bucket with one object
**When** a snapshot is created, listed, restored and deleted
**Then** each request succeeds and the restore reports one restored object

#### Scenario: Missing or unknown snapshot id

**Given** no snapshot with id `nope`
**When** restore or delete targets `nope`
**Then** the gateway answers 404 NoSuchSnapshot; an absent id answers 400 InvalidArgument

#### Scenario: Store without capability

**Given** a store without snapshot support
**When** any snapshot route is called
**Then** the gateway answers 501 NotImplemented
