---
github_issue_id: 1436
github_issue_url: https://github.com/alsotoes/momo/issues/1436
github_issue_title: "feat(server): configurable S3 request-header and QUIC accept timeouts"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation]
github_pr_id:
---
# Change: Configurable S3 Request-Header and QUIC Accept Timeouts

**PR:** https://github.com/alsotoes/momo/pull/1437

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1436 (business brief)
- https://github.com/alsotoes/momo/issues/1403 (adaptive systems maturity umbrella)
- https://github.com/alsotoes/momo/issues/1434 (native protocol control deadlines)

## Why

`native-control-timeouts-v1` unfroze the native `momo-tcp`/`momo-quic`
control deadlines, but two protocol deadlines remain hardcoded. The S3 gateway
uses a package-global `s3ReadHeaderTimeout = 10s` for every HTTP request and
response header read, so slow external clients or high-latency links can
false-timeout and operators cannot tune the bound. The QUIC listener uses a
fixed `quicAcceptTimeout = 30s` for accepting connections and streams, which
also blocks on slow accepts with no operator control. Both deadlines must
remain finite (slowloris protection); only the bound becomes configurable.

## What Changes

- `[s3] read_header_timeout` (seconds, default 10, valid 1..60) bounds S3
  HTTP request/response header reads.
- `[server] quic_accept_timeout` (seconds, default 30, valid 1..300) bounds
  `QUICListener.Accept` connection and stream acceptance.
- Replace package-global `s3ReadHeaderTimeout` reads with a per-communicator
  field; `ProtocolFactory` injects the configured value for `s3-tcp` and
  `s3-quic` on listen/accept and dial. Direct `NewS3Communicator` keeps the
  historical 10 s default.
- Thread the configured QUIC accept timeout into `QUICListener.Accept` for
  both connection and stream acceptance; direct construction keeps 30 s.
- Explicitly configured invalid or out-of-range values fail at config load
  with EINVAL; absent keys preserve historical behavior.

## Non-Goals

- Runtime reload (Phase 4 dynamic cluster parameters) or adaptive learning.
- Removing finite deadlines, or changing S3 body/stream progress bounds.
- Changing native `momo-tcp`/`momo-quic` control deadlines (already shipped
  in #1434).
- Changing outbound QUIC dialing, which already uses `[server] dial_timeout`.

## Risks

- Raising `[s3] read_header_timeout` widens the slowloris window; the 1..60 s
  ceiling keeps the bound finite.
- Raising `[server] quic_accept_timeout` holds listener resources longer on
  idle accept attempts; lowering it rejects slow handshakes sooner.
- Defaults reproduce the current 10 s and 30 s behavior for existing configs.
