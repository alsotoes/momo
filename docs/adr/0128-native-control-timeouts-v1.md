# 0128-native-control-timeouts-v1

## Status
Accepted

## Confidence
High

## Context
Native `momo-tcp` and `momo-quic` communicators hardcode 5 s control
read/write deadlines, 10 s operation timeouts, and an absolute `5 s + 1 s/MB`
copy deadline. WAN clients can false-timeout, operators cannot tune the
bound, and the copy heuristic is a size proxy rather than a progress bound.
The rolling idle wrapper can also overwrite direct stream deadlines, so the
configured values must be applied with explicit precedence.

## Decision
- Configurable Native Deadlines: The server SHALL parse positive `[server] native_control_timeout` and `[server] native_operation_timeout` values (seconds), defaulting to 5 and 10.
- Historical Defaults: Absent keys and direct communicator constructors SHALL keep 5 s control, 10 s operation, and 30 s idle timeouts.
- Factory Wiring: `ProtocolFactory` SHALL apply configured values to native communicators on listen/accept and dial.
- Deadline Precedence: An explicit read/write operation deadline SHALL take precedence over the rolling idle refresh, while an absolute handshake/metadata deadline still caps both.
- Progress-Aware Copy Bound: Payload copies SHALL use the rolling idle timeout on progress and SHALL NOT use the `5 s + 1 s/MB` absolute heuristic.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/089-native-deadlines-that-respect-progress.md

## References
- Issue: #1434
- PR: #1435
- Spec: `openspec/changes/native-control-timeouts-v1/`
- Blog: docs/blog/posts/089-native-deadlines-that-respect-progress.md

