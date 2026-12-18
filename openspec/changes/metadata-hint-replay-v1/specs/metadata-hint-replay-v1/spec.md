# Metadata-Hint Replay Cadence

## Purpose

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1446

Make the metadata-hint replay sweep cadence configurable within bounds,
serialize per-peer replays, and expose pending-hint/replay-lag telemetry while
preserving defaults and existing hint semantics.

## ADDED Requirements

### Requirement: Bounded configurable replay cadence

`[momofs]` SHALL accept `metadata_hint_replay_seconds` as an integer in
`[5, 3600]` with default `300`. Absent or empty values SHALL resolve to `300`.
Values outside the range or non-integer values SHALL fail configuration load
with an error wrapping `syscall.EINVAL` that names the key. The existing
`[momofs] metadata_ttl` `ENOTSUP` refusal SHALL remain unchanged.

#### Scenario: Default and absent key preserve five minutes

**Given** a valid configuration without `metadata_hint_replay_seconds`
**When** configuration loads
**Then** `MetadataHintReplaySeconds` is 300

#### Scenario: Valid override is accepted

**Given** a configuration with `[momofs] metadata_hint_replay_seconds = 60`
**When** configuration loads
**Then** `MetadataHintReplaySeconds` is 60

#### Scenario: Out-of-range value is refused

**Given** `metadata_hint_replay_seconds = 4` or `3601`
**When** configuration loads
**Then** loading fails with `syscall.EINVAL` naming
`metadata_hint_replay_seconds`

#### Scenario: Non-integer value is refused

**Given** `metadata_hint_replay_seconds = fast`
**When** configuration loads
**Then** loading fails and the error names `metadata_hint_replay_seconds`

#### Scenario: metadata_ttl remains refused

**Given** a configuration with `[momofs] metadata_ttl = 60`
**When** configuration loads
**Then** loading fails with `syscall.ENOTSUP` as before

### Requirement: Sweep uses the configured cadence

`startHintReplaySweep` SHALL accept a resolved interval, defaulting to five
minutes when non-positive (programmatic config), and SHALL call
`ReplayAllHints()` on each tick until cancellation. A nil provider SHALL return
an already-closed channel without starting a goroutine. Immediate replay on the
ALIVE transition SHALL remain unchanged, as SHALL hint TTL (`1h`) and per-peer
cap (`4096`).

#### Scenario: Sweep replays at the configured interval

**Given** a fake replayer and an interval of 10ms
**When** the sweep runs for several ticks and the context is cancelled
**Then** `ReplayAllHints` is called at least twice
**And** the sweep exits cleanly on cancel

#### Scenario: Missed ALIVE transition converges on the sweep

**Given** a pending hint for a peer that is now ALIVE but no transition fired
**When** the sweep runs with a short interval
**Then** the hint is replayed and cleared by `ReplayAllHints`

#### Scenario: Nil provider starts no goroutine

**Given** a nil provider
**When** `startHintReplaySweep` is called
**Then** it returns a closed channel with no goroutine leak

### Requirement: Per-peer replay serialization

The metadata RPC provider SHALL allow at most one active replay per peer. A
concurrent `ReplayMetadataHints(peer)` call for the same peer SHALL return
without starting a second replay; after the active replay completes the guard
SHALL be released so a later attempt runs. Other peers SHALL not be blocked.

#### Scenario: Concurrent same-peer replay is skipped

**Given** a peer replay is in flight
**When** another `ReplayMetadataHints` call for the same peer arrives
**Then** the second call returns without sending
**And** after the first finishes, a later call proceeds

#### Scenario: A failed replay releases the guard

**Given** a replay attempt for a peer fails to acknowledge
**When** the attempt returns
**Then** the per-peer guard is released and hints remain stored

### Requirement: Pending-hint statistics

`CASStore.MetadataHintStats` SHALL return the pending hint count and oldest
hint UnixNano timestamp across the bounded hints bucket (both 0 when empty).

#### Scenario: Pending statistics reflect stored hints

**Given** three hints across two peers with different creation times
**When** `MetadataHintStats` is called
**Then** pending is 3 and the oldest timestamp is the earliest hint
**And** deleting the earliest hint updates both values

#### Scenario: Empty and error cases

**Given** a store with no hints
**When** `MetadataHintStats` is called
**Then** pending and oldest are 0 with no error
**Given** a closed store
**When** `MetadataHintStats` is called
**Then** an error is returned

### Requirement: Prometheus metadata-hint metrics

The metrics exporter SHALL emit `momo_metadata_hints_pending` (gauge) and
`momo_metadata_hint_replay_lag_seconds` (gauge, age of the oldest pending
hint, 0 when empty or unavailable) on every scrape, both 0 when the storage
provider is absent.

#### Scenario: Scrape reflects pending hints and lag

**Given** a storage provider reporting 2 pending hints with an oldest timestamp
30 seconds ago
**When** `/metrics` is scraped
**Then** the output contains `momo_metadata_hints_pending 2` and a positive
`momo_metadata_hint_replay_lag_seconds`

#### Scenario: Zero series without provider or data

**Given** a collector with no metadata-hint stats provider
**When** `/metrics` is scraped
**Then** both series are emitted with value 0

### Requirement: Detailed health metadata-hints block

`/health/detailed` SHALL include a `metadata_hints` object with `pending`,
`oldest_unix_nano`, and `replay_lag_seconds` when the storage provider
implements the stats method, and SHALL omit it otherwise.

#### Scenario: Detailed health includes pending hints

**Given** a storage provider implementing `MetadataHintStats`
**When** `/health/detailed` is requested
**Then** JSON contains `metadata_hints` with pending, oldest timestamp, and
replay lag seconds

#### Scenario: Detailed health omits block without stats support

**Given** a storage provider without `MetadataHintStats`
**When** `/health/detailed` is requested
**Then** JSON does not contain `metadata_hints`

### Requirement: Protocol independence

The change SHALL NOT modify handshake framing or transport wire behavior; it
applies to metadata replication/hint replay on the P2P control path and leaves
S3/data transports unchanged.

#### Scenario: No wire change

**Given** any transport protocol
**When** metadata hints are stored and replayed
**Then** no new wire field is sent or expected
