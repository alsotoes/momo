# Bounded Filtered Metadata Search

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1465

Provide deterministic bounded metadata filtering without changing on-disk
schema.

## ADDED Requirements

### Requirement: Filtered search

`SearchMetadata` SHALL filter by prefix/suffix/hash/size/time, default limit
100 capped 1000, skip tombstones, return sorted FileMetadata, and reject
invalid ranges with `EINVAL`.

#### Scenario: Combined filters

**Given** entries logs/a.txt(5,h1), logs/b.txt(10,h2), data/c.bin(20,h3)
**When** SearchMetadata runs with prefix "logs/", suffix ".txt"
**Then** both logs entries return sorted

**When** min size 10 max 15
**Then** only h2 returns

**When** FromTime 150 ToTime 250
**Then** only h2 returns

**When** Limit 1
**Then** exactly one entry returns
