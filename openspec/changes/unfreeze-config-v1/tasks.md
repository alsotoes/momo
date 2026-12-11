# Tasks — Unfreeze Rebalance and Admission Scheduling Knobs

## Code
- [x] `[server] homeostasis_interval` with default 10 s, wired through
  `homeostasisInterval`.
- [x] `[rebalance]` peer saturation thresholds, domain scan cap, probe
  concurrency, and pass budget; defaults match the former constants.
- [x] Runner copies the domain bounds at construction so tests can shrink them
  without package state.
- [x] Validation rejects zero/out-of-range values with EINVAL.

## Tests
- [x] Config defaults, overrides, and invalid-value table.
- [x] `peerLoadTier` honours configured thresholds.
- [x] Runner maps configured domain bounds.
- [x] Existing rebalance/domain tests updated and green under `-race`.

## Docs
- [x] `docs/GUIDES/CONFIGURATION.md` documents every new key with its default.
- [x] ADR synced (`make adr-sync`).
- [x] Blog post per Rule 76.
