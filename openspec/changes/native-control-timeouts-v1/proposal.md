---
github_issue_id: 1434
github_issue_url: https://github.com/alsotoes/momo/issues/1434
github_issue_title: "feat(server): configurable native protocol control timeouts and progress-aware copy bound"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation]
github_pr_id:
---
# Change: Configurable Native Protocol Control Deadlines and Progress-Aware Copies

**PR:** https://github.com/alsotoes/momo/pull/1435

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1434 (business brief)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems maturity umbrella)

## Why

Native `momo-tcp` and `momo-quic` communicators hardcode 5 s control
read/write deadlines, 10 s operation timeouts, and an absolute `5 s + 1 s/MB`
copy deadline. WAN clients can false-timeout, operators cannot tune the
bound, and the copy heuristic is a size proxy rather than a progress bound.
The rolling idle wrapper can also overwrite direct stream deadlines, so the
configured values must be applied with explicit precedence.

## What Changes

- `[server] native_control_timeout` (seconds, default 5) for short control
  read/write deadlines and short operation timeouts.
- `[server] native_operation_timeout` (seconds, default 10) for OPRF
  evaluation/read and delete lease acquisition.
- Reuse `[server] idle_timeout` (default 30) for native `IdleTimeoutConn`
  instances and progress-aware payload copy.
- `IdleTimeoutConn` honors explicit per-operation read/write deadlines while
  preserving absolute deadlines and rolling idle refresh.
- Thread the configured values through `ProtocolFactory` for listen/accept
  and dial; direct constructors keep historical defaults.
- Remove the `5 s + 1 s/MB` copy heuristic from both native transports.

## Non-Goals

- Runtime reload (Phase 4 dynamic cluster parameters).
- S3 request-header timeout (separate inventory item 2.4).
- Changing protocol framing or removing finite deadlines.
