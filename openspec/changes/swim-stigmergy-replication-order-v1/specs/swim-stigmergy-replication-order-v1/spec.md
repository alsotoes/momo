# Decentralized SWIM-Gossip Stigmergy and Anti-Starvation

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1475

Let every node contribute local mode evidence through bounded SWIM gossip,
prevent stale-metric starvation with configurable decay, support size-bucketed
ordering, and persist learned stats across restarts.

## ADDED Requirements

### Requirement: Per-Node Observation and Bounded Gossip Digests

With `node_local_observation=true`, every node SHALL record local data-path
observations even when it is not the controller. Every node SHALL include a
bounded per-mode digest (at most 8 entries) in its gossip load summary.

#### Scenario: Non-controller records local observation
**Given** `node_local_observation=true` and a non-controller node
**When** a Chain upload completes locally
**Then** its local tracker records the observation

#### Scenario: Bounded digest rotation
**Given** a load summary with more than 8 mode digests
**When** it is encoded
**Then** the encoded digest is truncated to 8 entries and round-trips

### Requirement: Controller Gossip Aggregation

With `gossip_aggregation=true`, the controller SHALL merge each peer's newest
digest into its tracker and SHALL NOT re-merge an unchanged snapshot.

#### Scenario: Peer digest merged once
**Given** a peer reports digest timestamp T with stats for mode Chain
**When** the controller ticks twice with the same timestamp
**Then** the peer stats are merged exactly once

#### Scenario: Updated peer digest merged again
**Given** the peer later reports timestamp T+1
**When** the controller ticks
**Then** the newer stats are merged

### Requirement: Configurable Score Decay

With `score_decay_seconds > 0`, the controller SHALL periodically decay mode
sample confidence and rates toward the neutral prior by `score_decay_factor`
(0,1].

#### Scenario: Stale failure decays
**Given** a mode with failures and `score_decay_factor=0.5`
**When** decay runs
**Then** its sample count shrinks and success rate moves toward neutral

### Requirement: Contextual Size-Bucketed Ordering

`size_buckets` SHALL accept comma-separated ascending positive byte thresholds.
Observations SHALL update the matching size bucket, and `OrderForSize(size)`
SHALL rank using that bucket's stats while the global order remains available.

#### Scenario: Small and large workloads differ
**Given** a small bucket favoring Chain and a large bucket favoring Splay
**When** `OrderForSize` is called for each size
**Then** each returns its bucket-specific winner

#### Scenario: Invalid thresholds rejected
**Given** non-ascending or non-positive `size_buckets`
**When** config loads
**Then** loading fails with `EINVAL`

### Requirement: Durable Tracker State

With `persist_interval_seconds > 0`, tracker stats SHALL persist to the
`replication_mode_perf` BoltDB bucket under the node data directory and restore
on restart.

#### Scenario: Persist and restore
**Given** a tracker with observations and a configured store
**When** stats are saved and loaded into a new tracker
**Then** per-mode samples, success rate, latency, throughput, and error rate
are restored
