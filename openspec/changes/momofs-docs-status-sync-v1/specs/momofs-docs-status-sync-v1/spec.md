# momofs Docs Status Accuracy

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1619

Keep the momofs and comparison documents free of stale status claims and closed
tracking links.

## ADDED Requirements

### Requirement: Shipped status and open tracking

Every roadmap item SHALL either be checked with its shipped artifact links or
link an open tracking issue; limitation rows SHALL cite open issues only, and
the comparison matrix summary counts SHALL match the matrix rows.

#### Scenario: Shipped feature is marked implemented

**Given** metadata snapshots (#1457) shipped
**When** the reader checks ROADMAP, LIMITATIONS and RECOVERY
**Then** each document lists it as implemented with its artifact links

#### Scenario: Open gap points at an open issue

**Given** Merkle anti-entropy is not implemented
**When** the reader checks the docs
**Then** the gap links #1586, not the closed #1440
