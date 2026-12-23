---
github_issue_id: 1618
github_issue_url: https://github.com/alsotoes/momo/issues/1618
github_issue_title: "perf(p2p): compress large gossip heartbeat payloads"
github_issue_state: OPEN
github_issue_assignee: alsotoes
github_issue_labels: [enhancement, automation, severity:low, design]
github_pr_id: 1685
---
# Change: Capability-Gated Gzip Heartbeat Compression

**PR:** https://github.com/alsotoes/momo/pull/1685

**Related Issues:** https://github.com/alsotoes/momo/issues/1618

## Why

`docs/REFERENCE/P2P.md` listed heartbeat compression as future work: large
peer lists (bounded at 256 peers) cost WAN bytes on every heartbeat.

## What Changes

- `HeartbeatPayload` gains an optional capability trailer (`MCP1` magic +
  4-byte bits) appended after peer entries; older decoders ignore trailing
  bytes, so the trailer is mixed-version safe.
- `GossipCapHeartbeatGzip` capability bits stored per `Peer` (atomic OR).
- `MsgHeartbeatGzip` (type 32) carries gzip-compressed heartbeats to peers that
  advertised the capability. Compression runs once per heartbeat when the
  encoded payload is >= `HeartbeatCompressThreshold` (256 bytes) and only used
  when smaller; `gzip.BestSpeed` bounds CPU.
- `DecompressHeartbeatPayload` caps output at `maxPayloadSize` (zip-bomb
  defense); malformed/oversized compressed heartbeats are rejected with
  `EBADMSG` and counted.
- Counters `HeartbeatStats` + Prometheus `momo_gossip_heartbeat_compressed_total`,
  `_plain_total`, `_rejected_total` wired from the gossiper in `daemon_runtime`.
- Tests: caps trailer round-trip/legacy/junk, compression round-trip, oversized
  and malformed rejection, fanout selection (3 capable / 2 plain), receive path
  and rejected count; metrics zero/panic fallback.

## Non-Goals

- No change to other gossip messages; no Tunables knob for the threshold; no
  negotiated decompression library beyond stdlib gzip.
