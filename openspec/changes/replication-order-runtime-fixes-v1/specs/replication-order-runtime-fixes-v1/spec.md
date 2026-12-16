# Replication-Order Runtime Correctness Fixes

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1480

Fix live switching, gossip sample math, idle-only decay with optional canary
exploration, trusted PrimarySplay feedback accuracy/dial cost, and live
size-bucket routing.

## ADDED Requirements

### Requirement: Live Mode Switch on Reorder

`refreshOrder()` SHALL preserve the active mode identity when the order changes.
With `promotion_policy=promote_top` (default) it SHALL switch to the promoted
top mode when the durability floor allows; `follow_active` SHALL only realign
`currentIndex` without switching.

#### Scenario: Degraded mode replaced without RAM pressure
**Given** auto mode with active Chain at index 0 and the tracker promotes PrimarySplay
**When** `refreshOrder()` runs with low CPU/RAM
**Then** the controller switches to PrimarySplay, persists it, and sets the active-mode gauge

### Requirement: Delta-Only Gossip Aggregation

Peer digests SHALL be merged as per-peer deltas (`deltaSamples =
current.Samples - previous.Samples`), not cumulative snapshots; unchanged or
duplicate snapshots SHALL add zero; a sample counter reset SHALL merge the new
snapshot as a reset.

#### Scenario: Incremental peer samples
**Given** a peer digest with 2 samples then 3 samples
**When** the controller aggregates each new snapshot
**Then** total samples grow by 2 then 1, not 2 then 3 cumulative

### Requirement: Idle-Only Decay and Optional Canary

Decay SHALL only affect modes whose `LastUpdated` is at least the decay interval
old. An optional configurable canary (`canary_interval_seconds`,
`canary_mode`) SHALL periodically probe a configured mode; both default off.

#### Scenario: Active mode untouched
**Given** a mode observed just now and an idle mode
**When** decay runs
**Then** only the idle mode decays

#### Scenario: Canary probe
**Given** `canary_interval_seconds > 0` and `canary_mode` configured
**When** the interval elapses and durability allows
**Then** the controller switches to the canary mode

### Requirement: Accurate PrimarySplay Feedback Target

PrimarySplay feedback SHALL use the placement replica count for `replicas` and
`Success == (acked == replicas)`, so failed peer dials/handshakes report
failure. Feedback SHALL dial only the initial target daemon, not every daemon.

#### Scenario: Offline placement peer
**Given** placement targets 3 replicas and only 2 acknowledged
**When** the client reports feedback
**Then** `replicas=3`, `acked=2`, `success=false`

### Requirement: Live Size-Bucket Routing

When `size_buckets` is configured, server-coordinated uploads SHALL select
`Chain`/`Splay` using `OrderForSize(meta.Size)`; without buckets or for
client-driven modes the negotiated mode is unchanged.

#### Scenario: Small and large routing
**Given** bucket stats prefer Chain for small and Splay for large payloads
**When** server-coordinated uploads of each size are ingested
**Then** the selected topology follows the bucket order
