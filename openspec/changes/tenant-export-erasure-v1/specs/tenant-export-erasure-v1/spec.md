# Portable Tenant Archive and Erasure

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1461

Provide verifiable tenant export archives and explicit erasure checks.

## ADDED Requirements

### Requirement: Export and verify

`ExportTenantArchive(tenantID)` SHALL export tenant-prefixed objects with
base64 content and sha256 checksums bounded 1000 objects/16 MiB (`EFBIG`) and
reject invalid tenant ids (`EINVAL`); `VerifyTenantArchive` SHALL reject
malformed/checksum-mismatched archives.

#### Scenario: Export then verify and tamper

**Given** tenant t1 objects one/two
**When** ExportTenantArchive then VerifyTenantArchive run
**Then** 2 objects verified; tampered content fails verification

### Requirement: Verified erasure

`EraseTenant` SHALL delete tenant-prefixed namespace objects and tenant config
returning deleted count; `VerifyTenantErased` SHALL pass only when both absent
(`EBUSY` otherwise); invalid tenant ids `EINVAL`.

#### Scenario: Erase and verify

**Given** tenant t1 with 2 objects and config
**When** EraseTenant then VerifyTenantErased run
**Then** deleted=2 and verification passes
