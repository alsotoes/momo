# 0131-s3-quic-timeouts-v1

## Status
Accepted

## Confidence
High

## Context
`native-control-timeouts-v1` unfroze the native `momo-tcp`/`momo-quic`
control deadlines, but two protocol deadlines remain hardcoded. The S3 gateway
uses a package-global `s3ReadHeaderTimeout = 10s` for every HTTP request and
response header read, so slow external clients or high-latency links can
false-timeout and operators cannot tune the bound. The QUIC listener uses a
fixed `quicAcceptTimeout = 30s` for accepting connections and streams, which
also blocks on slow accepts with no operator control. Both deadlines must
remain finite (slowloris protection); only the bound becomes configurable.

## Decision
- Configurable S3 Request-Header Timeout: The server SHALL parse `[s3] read_header_timeout` as a positive integer number of seconds with default 10 and valid range 1..60. Absent keys SHALL keep 10 s; explicit invalid or out-of-range values SHALL fail loading with EINVAL.
- S3 Header Deadline Enforcement: The S3 communicator SHALL apply its configured header timeout to every HTTP request and response header read on its connection, and SHALL NOT remove the deadline. Direct `NewS3Communicator` construction SHALL keep the 10 s historical default.
- Configurable QUIC Accept Timeout: The server SHALL parse `[server] quic_accept_timeout` as a positive integer number of seconds with default 30 and valid range 1..300. Absent keys SHALL keep 30 s; explicit invalid or out-of-range values SHALL fail loading with EINVAL. `QUICListener.Accept` SHALL use the configured value for both connection acceptance and stream acceptance.
- Factory Wiring and Compatibility: `ProtocolFactory` SHALL inject configured S3 header and QUIC accept timeouts for all protocol surfaces: `s3-tcp`, `s3-quic`, and the `momo-quic`/`s3-quic` listener paths. Direct constructors without factory configuration SHALL keep historical defaults, and no wired path SHALL read the old package-global hardcoded deadline instead of its configured value.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/090-http-headers-and-quic-accepts-need-bounds.md

## References
- Issue: #1436
- PR: #1437
- Spec: `openspec/changes/s3-quic-timeouts-v1/`
- Blog: docs/blog/posts/090-http-headers-and-quic-accepts-need-bounds.md

