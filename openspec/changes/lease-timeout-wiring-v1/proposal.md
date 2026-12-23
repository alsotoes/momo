---
github_issue_id: 1636
github_issue_url: https://github.com/alsotoes/momo/issues/1636
github_issue_title: "feat(p2p): wire [p2p] lease_timeout into destructive-operation lease callers"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:medium, design]
github_pr_id: 1679
---
# Change: Wire lease_timeout Into the S3 Delete Lease

**PR:** https://github.com/alsotoes/momo/pull/1679

**Related Issues:** https://github.com/alsotoes/momo/issues/1636, https://github.com/alsotoes/momo/issues/1323

## Why

`[p2p] lease_timeout` was documented but refused at load with `ENOTSUP` (#1323)
because no caller consumed it; the S3 delete lease hardcoded 10s. The key looked
supported but could not be set.

## What Changes

- Config accepts `lease_timeout` with bounds `1..3600` seconds (`EINVAL`
  otherwise); unset keeps the default 10.
- `S3Communicator` gains `deleteLeaseTimeout` (zero value = 10s default) with
  `SetDeleteLeaseTimeout`; `acquireDeleteLease` consumes it.
- `daemonRuntime.configureCluster` wires `cfg.P2P.LeaseTimeout` next to
  `SetLeaseAcquirer` when the lease manager exists.
- Native delete keeps its caller-supplied operation timeout (#666 semantics).
- Config honesty test updated: `metadata_ttl` stays refused, `lease_timeout`
  accepted; new config and lease-capture tests.

## Non-Goals

- No native-path change, no lease renewal semantics change, no coordination
  election TTL change (`[coordination]` keeps its own TTL).
