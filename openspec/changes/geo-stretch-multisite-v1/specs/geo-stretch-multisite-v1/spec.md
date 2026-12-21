# Geo Stretch and Multi-Region Design

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1455

Approve explicit stretch and async multisite modes with site-loss, quorum,
RPO/RTO and compatibility semantics before implementation.

## ADDED Requirements

### Requirement: Explicit modes

The design SHALL distinguish Mode A synchronous two-zone stretch (majority +
witness write floor, minority site read-only) from Mode B asynchronous
multisite (local commit + bounded WAN replication, per-bucket/tenant sync policy
with RPO). Single-region default SHALL remain unchanged.

#### Scenario: Minority site cannot write

**Given** Mode A and site loss leaving a minority without witness
**When** write is attempted
**Then** lease/quorum fails closed (`EIO`); reads remain available

#### Scenario: Async RPO visibility

**Given** Mode B replication lag exceeds policy RPO
**When** telemetry is scraped
**Then** lag/RPO violation is visible and writes do not claim sync durability

### Requirement: Compatibility and rollback

Design SHALL define placement identity/epoch inclusion of site/witness,
metadata replication across sites, conflict handling via existing vector
clocks/LWW, and rollback to single-region default.

#### Scenario: Mismatched topology

**Given** nodes with differing site/witness placement fingerprint
**When** epoch guard compares advertisements
**Then** mismatch is detected and new writes refused until operator fixes config
