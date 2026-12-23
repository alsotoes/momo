# Pin Surface and Auto-Pin Policy

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1577

Expose GC pinning on the S3 gateway, add an opt-in prefix auto-pin policy, and
report active pins.

## ADDED Requirements

### Requirement: S3 pin subresource

The gateway SHALL expose `PUT`, `GET` and `DELETE` on
`/{bucket}/{key}?pin`: PUT pins the object's current hash with optional reason
and RFC3339 expiry, GET returns the active pin record, DELETE releases it.
Missing key SHALL answer 404 `NoSuchKey`; an unpinned GET SHALL answer 404
`NoSuchPin`; a store without the pin capability SHALL answer 501.

#### Scenario: Pin round trip

**Given** an object
**When** PUT ?pin with reason and expiry runs, then GET, then DELETE, then GET
**Then** the pin is reported, then removed, then 404 NoSuchPin

### Requirement: Auto-pin policy

`[pins] auto_pin_prefixes` SHALL pin every new write whose name starts with a
listed prefix after the write succeeds (identity `policy:auto-pin`), honoring
`auto_pin_expiry_days` (0 = no expiry). Invalid prefixes or expiry SHALL fail
config load with EINVAL.

#### Scenario: Prefix match pins

**Given** auto_pin_prefixes `legal/` and expiry 30
**When** `legal/contract` is written and `other/file` is written
**Then** only the legal object's hash is pinned with a future expiry

#### Scenario: Invalid config rejected

**Given** auto_pin_expiry_days 36501
**When** config loads
**Then** loading fails with EINVAL

### Requirement: Pin telemetry

The metrics endpoint SHALL expose `momo_pins_active` and `/health/detailed`
SHALL include a `pins` block with the active count when the storage provider
supports PinStats.

#### Scenario: Provider reports active count

**Given** a store with two active pins
**When** metrics are scraped
**Then** `momo_pins_active 2` is exported
