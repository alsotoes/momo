# Capability-Tag Tier Placement

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1453

Allow opt-in preferred-tier placement using node capability tags with safe
fallback and default-preserving behavior.

## ADDED Requirements

### Requirement: Capability tags and config

`[daemon.N] tier` SHALL accept hot/warm/cold or empty (`EINVAL` otherwise) and
SHALL be included in placement identity; `[tiering] enabled` requires a valid
`preferred_tier`.

#### Scenario: Invalid config rejected

**Given** tier `magnetic`
**When** config loads
**Then** returns EINVAL

### Requirement: Preferred tier placement and fallback

When enabled, Placement SHALL restrict eligible nodes to preferred tier if any
exist, otherwise fall back to all eligible nodes; disabled preserves behavior.

#### Scenario: Hot tier and warm fallback

**Given** nodes a/hot, b/cold, c/hot and preferred hot
**When** Placement runs
**Then** replicas are hot; changing preferred to warm with no warm nodes falls
back to any eligible node
