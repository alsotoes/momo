# Dot-Segment Safe Blob Hashes

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1670

Allow dotted stripe names while keeping blob paths inside the store.

## ADDED Requirements

### Requirement: Dots allowed only as safe components

`LocalBlobStore` SHALL accept dots in blob names such as `hl.stripe.0` and
reject names whose full value or fixed 2-character path components are `.` or
`..`.

#### Scenario: Striped and dotted names work

**Given** a `LocalBlobStore`
**When** a dotted hash such as `hl.stripe.0` is stored and read
**Then** the round-trip succeeds.

#### Scenario: Dot traversal components rejected

**Given** a `LocalBlobStore`
**When** a hash such as `......` or `a..b..c` is passed
**Then** the operation returns `syscall.EINVAL`.
