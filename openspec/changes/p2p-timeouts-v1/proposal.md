---
github_issue_id: 1421
github_issue_url: https://github.com/alsotoes/momo/issues/1421
github_issue_title: "feat(p2p): configurable transport read/write timeouts; QUIC honours dial_timeout"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation]
github_pr_id:
---
# Change: Configurable P2P Transport Timeouts; QUIC Dial Consistency

**PR:** https://github.com/alsotoes/momo/pull/1422

**Related Issues:**
- https://github.com/alsotoes/momo/issues/1421 (business brief)
- https://github.com/alsotoes/momo/issues/1403 (umbrella: adaptive systems maturity)

## Why

The P2P transport used hardcoded 5 s write and 30 s read deadlines for every
gossip, metadata, lease and blob-presence RPC. WAN clusters can false-timeout
on writes; fast clusters may want quicker dead-peer detection. Separately, the
QUIC data dial still ignored `[server] dial_timeout` while TCP honoured it.

## What Changes

- `[p2p] write_timeout` (seconds, default 5)
- `[p2p] read_timeout` (seconds, default 30)
- Threaded through `TCPTransportConfig`; zero/programmatic config keeps the
  historical defaults.
- QUIC dial uses `DialTimeout()` (default stays 10 s).

## Non-Goals

- Hot-reloading P2P timeouts at runtime (Phase 4 dynamic cluster params).
- Changing gossip/SWIM intervals, fanout, or suspicion behavior.
