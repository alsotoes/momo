# 0095-daemon-runtime-decomposition

## Status
Accepted

## Confidence
High

## Context
`Daemon` (`src/server/server.go`) is a single 933-line function with cognitive complexity 399. The lint/Sonar gate measures *changed* functions at 15, so any edit to `Daemon` fails new-code CI. That blocks the remaining #1149 work: replication-state injection (Phase 3) and dependency wiring (Phase 5) both need to change `Daemon`. It also makes routine daemon changes dangerous.

## Decision
- Behavior Preservation: The refactor changes only function boundaries; observable behavior, logs, ACK placement, error returns, and shutdown ordering stay identical.
- Complexity Budget: Every function produced by the decomposition fits the 15-point gocognit budget on new code.
- No Regression in Failure Paths: Every failure path keeps its original error/ACK outcome and metric increments.

## Consequences
### Positive
- Every function in the boot, accept, and ingest path fits the 15-point cognitive budget, so the daemon can be changed again.
- #1149 Phases 3 and 5 (state injection and dependency wiring) become implementable.
- The runtime struct gives future per-node features one place to obtain their dependencies.

## Alternatives Considered
- **Alternative A**: Incrementally extract helpers while leaving `Daemon` mostly intact.
- **Alternative B**: Suppress the complexity finding for `Daemon` with a nolint directive.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/079-daemon-runtime-decomposition.md

## References
- Issue: #1395
- PR: 
- Spec: `openspec/changes/daemon-runtime-decomposition/`
- Blog: docs/blog/posts/079-daemon-runtime-decomposition.md

