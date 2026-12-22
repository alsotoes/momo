# Change: Unfreeze Rebalance and Admission Scheduling Knobs

**PR:** https://github.com/alsotoes/momo/pull/1407

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1406
- https://github.com/alsotoes/momo/issues/1403 (umbrella: adaptive systems maturity)

## Why

Operational values were baked into source: the admission controller sampled
pressure every 10 s, and the rebalance loop treated a peer as saturated at a
fixed 95% disk / 1000 in-flight, probed at most 64 blobs with 8 probes and a
10 s budget. Changing any of them required a rebuild, and a large or slow
cluster could not tune the pass at all.

## What Changes

Add config keys with defaults equal to today's behavior:

- `[server] homeostasis_interval`
- `[rebalance] peer_disk_saturated`, `peer_inflight_saturated`,
  `domain_probe_scan_cap`, `domain_probe_concurrency`,
  `domain_cycle_budget_seconds`

Invalid values are rejected at load; absent keys keep the historical defaults.

## Non-Goals

- `MaxFileSize` and network dial/idle timeouts are cross-layer capabilities and
  need their own change so every layer agrees on one limit.
- `metadata_ttl` and `lease_timeout` stay refused until their features exist.
