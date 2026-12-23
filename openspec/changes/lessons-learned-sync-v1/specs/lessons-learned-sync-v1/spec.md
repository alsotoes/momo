# LESSONS_LEARNED Status Accuracy

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1590

Keep `docs/CORE/LESSONS_LEARNED.md` free of duplicated sections and stale
claims, with every item's status linked to its implementing artifact or its
tracking issue.

## ADDED Requirements

### Requirement: Accurate per-item status

Each lesson item SHALL carry a status line: Implemented (with artifact links),
Partial (with done + remaining tracking issue), or Missing (with tracking
issue). Sections SHALL be numbered without duplicates within a source system.

#### Scenario: Reader checks a shipped feature

**Given** an implemented feature (e.g. snapshots)
**When** the reader opens the item
**Then** the status line links the implementing issues/PRs

#### Scenario: Reader checks a pending feature

**Given** a partial or missing feature
**When** the reader opens the item
**Then** the status line links the open tracking issue

### Requirement: No contradictory claims

The document SHALL NOT state that a shipped feature is missing, and the
summary tables SHALL place each item in exactly one of Implemented, In progress
or Missing.

#### Scenario: Summary consistency

**Given** the status summary tables
**When** an item is listed
**Then** its table matches the item's status line
