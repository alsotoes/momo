# Capacity-Aware CRUSH Weights and Bounded Drain

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1409

## Purpose

Let a cluster use heterogeneous capacity honestly: heavier nodes own
proportionally more data, and a drained node sheds what it no longer owns.

## Requirements

### Requirement: Weighted Placement

Each daemon's configured weight reaches CRUSH placement through one shared
ClusterMap constructor.

#### Scenario: Heavy node owns more
**Given** nodes weighted 9 and 1
**When** many objects are placed with replication factor 1
**Then** the heavy node receives the clear majority of first placements

### Requirement: Drain Flag

A node with `drain = true` is excluded from new placements, and its existing
blobs migrate to their placement holders.

#### Scenario: Drained node sheds
**Given** a local blob and a cluster map where self is draining
**When** the placement pass runs
**Then** the blob is pushed to a placement holder before the local copy is dropped

### Requirement: Safety

A placement pass never drops a blob before its push succeeds and never moves a
blob this node still owns.

#### Scenario: Push failure
**Given** the placement holder is unreachable
**When** the pass runs
**Then** the local copy stays in place

### Requirement: Dry Run

`dry_run=true` reports intended migrations without pushing or dropping bytes.

#### Scenario: Sizing a weight change
**Given** dry_run enabled and a drained node
**When** the pass runs
**Then** it reports the move and the blob remains local
