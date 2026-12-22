# Change: Configurable Outbound Dial and Idle Timeouts

**PR:** https://github.com/alsotoes/momo/pull/1412

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1411
- https://github.com/alsotoes/momo/issues/1403 (umbrella: adaptive systems maturity)

## Why

Inbound deadlines were configurable, but outbound connections used a hardcoded
10 s dial timeout and 30 s idle timeout. A WAN cluster could not tolerate slower
dials; a LAN cluster could not fail over faster. The asymmetry was invisible
until an operator needed it.

## What Changes

- `[server] dial_timeout` (default 10 s) and `[server] idle_timeout`
  (default 30 s), validated > 0.
- `common.DialSocketWithContextAndTimeouts` takes explicit values;
  `Configuration.DialTimeout()` / `IdleTimeout()` resolve config-or-default.
- The protocol factory and the metrics replication broadcast use configured
  values; `DialSocket` keeps defaults for callers without config.

## Non-Goals

- `MaxFileSize` remains a separate coordinated change across storage,
  transport, client, and FUSE.
