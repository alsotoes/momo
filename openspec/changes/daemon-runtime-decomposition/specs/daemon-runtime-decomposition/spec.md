# Daemon Runtime Decomposition

> GitHub Issue URL: https://github.com/alsotoes/momo/issues/1395

## Purpose

Make the server daemon changeable again by reducing every function in the accept/ingest path below the 15-point cognitive-complexity budget, without changing observable behavior.

## Requirements

### Requirement: Behavior Preservation

The refactor changes only function boundaries; observable behavior, logs, ACK placement, error returns, and shutdown ordering stay identical.

#### Scenario: Existing tests pass unchanged
**Given** the daemon and its handlers before the refactor
**When** the code is decomposed into `daemonRuntime` helpers
**Then** the existing daemon, replication, versioning, and E2E tests pass without modification
**And** log lines, ACK placement, error returns, and shutdown ordering are unchanged

### Requirement: Complexity Budget

Every function produced by the decomposition fits the 15-point gocognit budget on new code.

#### Scenario: Every extracted function fits the gate
**Given** the decomposed daemon
**When** gocognit evaluates the changed code at the 15-point limit
**Then** no changed or new function exceeds 15

### Requirement: No Regression in Failure Paths

Every failure path keeps its original error/ACK outcome and metric increments.

#### Scenario: Auth, validation, and replication failures
**Given** a rate-limited source, an invalid hash/name/size, a read failure, a forwarding failure, or a short write quorum
**When** the daemon handles the request
**Then** it returns the same error/ACK outcome and increments the same metrics as before the refactor

## Consequences

### Positive
- Every function in the boot, accept, and ingest path fits the 15-point cognitive budget, so the daemon can be changed again.
- #1149 Phases 3 and 5 (state injection and dependency wiring) become implementable.
- The runtime struct gives future per-node features one place to obtain their dependencies.

### Negative
- One more indirection (`daemonRuntime`) between `Daemon` and its helpers.
- A large one-shot diff; reviewed against unchanged tests to confirm behavior preservation.

## Alternatives Considered

**Alternative A:** Incrementally extract helpers while leaving `Daemon` mostly intact. — Pros/Cons: smaller steps, but any intermediate commit changes `Daemon`, which itself fails the new-code complexity gate, so the extraction must land atomically anyway.

**Alternative B:** Suppress the complexity finding for `Daemon` with a nolint directive. — Pros/Cons: trivial, but violates the standards rule that thresholds are never raised or silenced to hide a hotspot, and leaves the function unchangeable in spirit.
