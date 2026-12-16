# Peer-Hop Contextual Mode and Observation Guards

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1483

Ensure size-bucket contextual routing and data-path observations run only on
primary client uploads, and make PrimarySplay feedback honor node-local
observation on non-controller nodes.

## ADDED Requirements

### Requirement: Peer Forwards Keep Negotiated Mode

Peer-forwarded uploads (`comm.IsPeer() == true`) SHALL NOT be re-routed by
`contextualMode`; only primary client uploads apply `OrderForSize(size)`.

#### Scenario: Secondary Chain peer ignores size bucket
**Given** `size_buckets` configured and `OrderForSize` prefers Splay
**When** a peer connection forwards a Chain upload to this node
**Then** the node keeps Chain and continues the chain forwarding

#### Scenario: Primary client still routes by size
**Given** a non-peer client upload and `size_buckets` configured
**When** the upload is ingested
**Then** the primary applies `contextualMode` as configured

### Requirement: Peer Hops Do Not Record Data-Path Observations

`observeDataPath` SHALL NOT run for peer-forwarded hops. Primary uploads SHALL
continue recording under the existing `observation_source` and sampling policy.

#### Scenario: Peer hop skipped
**Given** `observation_source=data_path` and `node_local_observation=true`
**When** a job with `comm.IsPeer() == true` finalizes
**Then** no observation is recorded

#### Scenario: Primary upload recorded
**Given** the same configuration and a non-peer communicator
**When** the job finalizes
**Then** one observation is recorded

### Requirement: Non-Controller Local Feedback Records Locally

`RecordUploadFeedback` SHALL record locally on a non-controller when
`node_local_observation=true`, and SHALL drop feedback otherwise unless the
node is the controller.

#### Scenario: Non-controller with node-local observation
**Given** a non-controller node with `node_local_observation=true`
**When** valid PrimarySplay feedback arrives
**Then** it is recorded in the local tracker (available for gossip)

#### Scenario: Non-controller without node-local observation
**Given** a non-controller node with `node_local_observation=false`
**When** feedback arrives
**Then** it is ignored without error
