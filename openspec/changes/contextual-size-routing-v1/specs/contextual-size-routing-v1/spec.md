# Contextual Size-Bucket Routing Gate

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1482

Make the configured `[replication_order] size_buckets` surface honest: reject
configurations that can never apply buckets, audit-log the client-driven
PrimarySplay case, and preserve defaults with no wire change.

## ADDED Requirements

### Requirement: Reject impossible size-bucket configurations at load

When `[replication_order]` is enabled with a non-empty `size_buckets` list, the
configuration loader SHALL require at least one server-side forwarding mode
(`Chain` or `Splay`) in `[global] replication_order`. If none exists (for
example PrimarySplay-only or None-only orders), loading SHALL fail with an error
wrapping `syscall.EINVAL` that names `size_buckets` and the required modes.

#### Scenario: PrimarySplay-only order with buckets is refused

**Given** `[global] replication_order = 3` (PrimarySplay only)
**And** `[replication_order] mode = auto` with `size_buckets = 1024`
**When** the configuration is loaded
**Then** loading fails with `syscall.EINVAL` mentioning `size_buckets`
**And** the error names `Chain`/`Splay` as the required modes

#### Scenario: None-only order with buckets is refused

**Given** `[global] replication_order = 0`
**And** `[replication_order] mode = auto` with `size_buckets = 1024`
**When** the configuration is loaded
**Then** loading fails with `syscall.EINVAL` mentioning `size_buckets`

#### Scenario: Mixed order with buckets remains valid

**Given** `[global] replication_order = 3,2,1` (PrimarySplay, Splay, Chain)
**And** `[replication_order] mode = auto` with `size_buckets = 1024,4096`
**When** the configuration is loaded
**Then** loading succeeds and `SizeBuckets` retains both thresholds

#### Scenario: Disabled ordering and empty buckets preserve defaults

**Given** `[replication_order]` is absent or `mode = off`
**When** the configuration is loaded
**Then** loading succeeds regardless of `[global] replication_order`
**And** `SizeBuckets` remains empty

#### Scenario: Mixed-order empty buckets remain valid

**Given** `[global] replication_order = 3`
**And** `[replication_order] mode = auto` with no `size_buckets`
**When** the configuration is loaded
**Then** loading succeeds with empty `SizeBuckets`

### Requirement: Runtime audit warning for ignored PrimarySplay buckets

When contextual routing is enabled with non-empty `size_buckets` and the
negotiated upload mode is `PrimarySplay`, `contextualMode` SHALL return the
mode unchanged (client-driven fan-out is not rewritten) and SHALL emit one
bounded `AUDIT:` log line per daemon noting that size buckets apply only to
server-coordinated `Chain`/`Splay` uploads. Repeated PrimarySplay uploads SHALL
NOT repeat the log line.

#### Scenario: PrimarySplay upload keeps mode and logs once

**Given** contextual routing enabled with `size_buckets` and dynamic order
**When** two PrimarySplay uploads are negotiated
**Then** `contextualMode` returns PrimarySplay for both
**And** exactly one audit log line is emitted

#### Scenario: Chain and Splay uploads still route by size

**Given** contextual routing enabled with `size_buckets = 1024`
**When** a small Chain upload and a large Chain upload are negotiated
**Then** the small upload keeps Chain and the large upload routes to Splay
**And** no PrimarySplay audit line is emitted

### Requirement: No wire or protocol change

The gate SHALL NOT modify handshake framing or any transport behavior; all
protocols (momo-tcp, momo-quic, s3-tcp, s3-quic) keep existing behavior.

#### Scenario: Existing protocol paths are unchanged

**Given** any transport protocol
**When** uploads are served with the gate enabled or disabled
**Then** no new wire field is sent or expected
