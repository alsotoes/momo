# Bolt Hot-Path Completion

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1635

Complete or honestly document the remaining Bolt performance items B1, B3, B7
and B8.

## ADDED Requirements

### Requirement: Lock-free pheromone selection

`antColonyRouter` SHALL read and update trails without locking for node ids in
the table range, preserve the reward/penalty/evaporation/tuning semantics for
all ids (including overflow ids), and select without data races.

#### Scenario: Overflow id behaves like table id

**Given** a router and a node id beyond the table range
**When** RecordSuccess, RecordFailure and Evaporate run
**Then** GetPheromone reflects reward, penalty and decay

#### Scenario: Concurrent access is race-free

**Given** concurrent RecordSuccess/RecordFailure/SelectReplica/Evaporate calls
**When** the tests run under -race
**Then** no data race is reported

### Requirement: Zero-allocation ring lookup

Metadata ring lookups SHALL hash string keys without heap allocation and match
the stdlib CRC32C result.

#### Scenario: Parity and allocation

**Given** any key
**When** the ring hashes it
**Then** the result equals `crc32.Checksum` with the ring table and Lookup
reports 0 allocs/op in `BenchmarkMetadataRingLookup`
