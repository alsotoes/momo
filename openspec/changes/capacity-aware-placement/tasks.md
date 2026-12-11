# Tasks — Capacity-Aware CRUSH Weights and Bounded Drain

## Code
- [x] `[daemon.N] weight` with default 1 (>= 1) and `drain` boolean.
- [x] `common.NewClusterMap` used by the data listener, version replication,
  and rebuild source.
- [x] Placement pass: push-before-drop, owned-blob skip, bounded by
  `placement_scan_cap` and `max_shed_per_cycle`.
- [x] `[rebalance] dry_run` logs intended moves without mutating bytes.

## Tests
- [x] Config: weight default, explicit value, negative rejection.
- [x] ClusterMap carries weights/domains; placement favours the heavy node.
- [x] Pass migrates unowned blobs, keeps owned blobs, honours dry-run, and
  retains the blob on push failure.

## Docs
- [x] `docs/GUIDES/CONFIGURATION.md`: daemon `weight`, `placement_scan_cap`,
  `dry_run`.
- [x] ADR synced (`make adr-sync`).
- [x] Blog post per Rule 76.
