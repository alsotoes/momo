# Opt-In CRUSH Tree Placement

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1454

Provide deterministic domain-aware tree placement opt-in with distinct
fingerprint while preserving flat defaults.

## ADDED Requirements

### Requirement: Opt-in tree selection

When `TreePlacement`/`placement_crush_tree` is enabled, Placement SHALL select
one node per failure domain by deterministic score then fill remaining replicas;
disabled/default behavior SHALL remain flat weighted rendezvous. Fingerprint
SHALL differ between algorithms.

#### Scenario: Tree spreads domains deterministically

**Given** nodes across rack-a/rack-b/rack-c and RF=2
**When** TreePlacement runs for obj-1 twice
**Then** both results are equal and have distinct domains

#### Scenario: Default unchanged

**Given** TreePlacement false
**When** Placement/fingerprint run
**Then** flat wrr-lite-v1 behavior and fingerprint are unchanged
