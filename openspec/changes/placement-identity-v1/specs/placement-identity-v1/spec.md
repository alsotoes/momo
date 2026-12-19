# Placement Identity Fingerprint

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1438

Detect placement disagreement before silent divergence and provide a
pre-rollout diff tool while keeping reads available.

## ADDED Requirements

### Requirement: Canonical fingerprint

`PlacementFingerprint` SHALL be deterministic over sorted node identity,
address, normalized domain, weight, drain flag and algorithm version; reordered
nodes SHALL yield the same fingerprint; weight/domain/drain changes SHALL alter
it.

#### Scenario: Same and changed config

**Given** a cluster map and a reordered identical copy
**When** fingerprints are computed
**Then** they match; changing a weight, domain or drain flag changes the hash

### Requirement: Gossip mismatch guard

Peers SHALL advertise bounded placement fingerprints via `MsgPlacement`
(malformed/oversized -> `EBADMSG`); mismatch SHALL be logged/audited, exposed in
metrics and `/health/detailed` `placement`, and new writes SHALL be refused
while reads stay available.

#### Scenario: Mismatch detected

**Given** two nodes with different placement fingerprints
**When** gossip placement advert arrives
**Then** mismatch gauge is 1, health shows mismatch, and new writes are refused

### Requirement: Placement-diff tool

`DiffPlacements` and `-imp placement-diff -config A -config2 B` SHALL sample
deterministic hashes and report movement percentage, domain violations and
capacity skew; nil maps fail with `EINVAL`.

#### Scenario: Diff reports movement

**Given** two maps differing by one drained node
**When** DiffPlacements samples 200 hashes
**Then** mismatch is true and movement percentage is greater than zero
