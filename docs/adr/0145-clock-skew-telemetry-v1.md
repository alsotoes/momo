# 0145-clock-skew-telemetry-v1

## Status
Accepted

## Confidence
High

## Context
The replication-mode update guard rejects timestamps more than ten minutes in
the future to stop a skewed or hostile clock from freezing the cluster's mode.
That guard is a correctness barrier and must not be weakened. Operators have no
telemetry, though, to tell whether refusals are due to bad NTP, which source
was rejected, or how far ahead the observed clock skew was.

Adaptive gap 2.2 recommends keeping the guard fixed and exposing observed skew
and refusal counts so operators fix time sources rather than weakening the
guard. This change implements that observability layer without changing apply
semantics.

## Decision
- Observed future skew is recorded: `ReplicationState` SHALL record the maximum positive future skew (`timestamp - now`) observed on every apply attempt with a non-zero timestamp. The recorded value SHALL be monotonic and SHALL NOT trigger any behavior change.
- Skew refusals are counted with last timestamp and source: When an update's timestamp exceeds `now + maxReplicationClockSkew`, the state SHALL increment the refusal count, record the refusal time, and record a sanitized bounded source (the authenticated remote address when available). Stale or duplicate timestamps SHALL NOT increment the skew refusal count. The guard constant SHALL remain `10 * time.Minute` and the returned state / applied flag SHALL remain unchanged.
- Prometheus series expose skew and refusals: The metrics collector SHALL emit `momo_replication_clock_skew_seconds` (gauge, max observed future skew), `momo_replication_clock_skew_refusals_total` (counter, skew refusals), and `momo_replication_clock_skew_last_refusal_timestamp_seconds` (gauge, Unix seconds of last refusal). Series SHALL be emitted with zero values when no provider is installed, SHALL carry no source label, and SHALL reflect the current provider on each scrape.
- /health/detailed exposes clock-skew block: The metrics collector SHALL include a `replication_clock_skew` object in `/health/detailed` with `max_observed_skew_seconds`, `refusal_count`, `last_refusal_unix_nano`, and `last_refusal_source` when a provider is installed, and SHALL omit it when no provider is installed.
- Daemon wiring and control handler source: The daemon runtime SHALL install the replication-state telemetry provider on its metrics collector. The change-replication control handler SHALL pass the authenticated remote address as the source to `ReplicationState.applyFrom`.
- Protocol independence: The change SHALL NOT modify handshake, wire, or protocol behavior; it applies to the native change-replication control channel and leaves S3/data paths unchanged.

## Consequences


## Alternatives Considered
None documented.

## Implementation Status
- **Code**: Done
- **Tests**: Done
- **Docs**: Done
- **Blog post**: docs/blog/posts/099-when-the-clock-says-tomorrow.md

## References
- Issue: #1447
- PR: #1494
- Spec: `openspec/changes/clock-skew-telemetry-v1/`
- Blog: docs/blog/posts/099-when-the-clock-says-tomorrow.md

