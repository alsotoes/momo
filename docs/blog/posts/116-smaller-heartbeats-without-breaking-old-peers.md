---
title: "Smaller Heartbeats Without Breaking Old Peers"
date: "2026-12-23T18:00:00Z"
draft: false
post_type: architecture
tags:
  - p2p
  - gossip
  - compression
categories:
  - p2p
summary: "Gate gzip-compressed gossip heartbeats behind a payload capability trailer that old decoders ignore: compress once per heartbeat, send MsgHeartbeatGzip only to capable peers, cap inflate at 1 MiB, and count every rejection."
artifacts: [{type: spec, path: openspec/changes/gossip-heartbeat-compression-v1}, {type: issue, id: "1618"}]
related: ["016-p2p-gossip-swim", "102-gossip-tunables-without-restart", "103-phi-accrual-without-guessing"]
difficulty: "intermediate"
pattern: "trailer-negotiation-for-mixed-versions"
teaches:
  - "Why trailing payload bytes are a safe capability channel"
  - "Why compression is gated per peer, not per cluster"
  - "How to bound decompression before trusting it"
---

Every heartbeat carries the sender's peer list (up to 256 peers, each with an
ID and address) to a fanout of random alive peers. On a large cluster that is
several kilobytes per second per node — over WAN links, a lot of bytes to say
"nothing changed". The P2P reference listed heartbeat compression as future work. This is how it shipped without breaking a single old node.

## The Compatibility Trap

The obvious design — gzip the payload and send it — breaks rolling upgrades:
an older peer expects `[peer count][peer entries]` after the 4-byte count, so
gzip bytes look like a corrupt heartbeat and membership stops spreading to it.
Sending a compressed message type only to peers we *know* support it solves
the break, but how do you learn support? A new negotiation RPC is a second
protocol to get right, and it must itself handle old peers that don't reply.

The trick is already in the payload. Old `DecodeHeartbeatPayload` loops over the
counted peer entries and returns, ignoring whatever follows them. So the
encoder appends an optional 8-byte capability trailer after the last entry:
4-byte magic `MCP1` plus 4 capability bits. Old decoders ignore it; new decoders
read it if the remaining length is exactly 8 and the magic matches. That single
trailer carries `GossipCapHeartbeatGzip` from every heartbeat, in both
directions, with no extra message and no handshake.

## Compress Once, Send Per Peer

`sendHeartbeat` encodes the plain payload once. If it is at least 256 bytes, it
tries gzip at `BestSpeed` once, and only keeps the compressed copy when it is
actually smaller. Then the fanout loop picks per peer: a peer whose stored
capability bits include `GossipCapHeartbeatGzip` gets a `MsgHeartbeatGzip` RPC
over the same transport; everyone else gets the plain `MsgHeartbeat`. A peer
that never sends the trailer (an old binary) never sees the new type, and a
peer that restarts and forgets its caps simply receives plain heartbeats until
its next trailer re-teaches us. Capability bits are monotonic per peer.

The receiver accepts both message types. `MsgHeartbeatGzip` inflates through
`io.LimitReader` capped at 1 MiB + 1 — one byte over and the payload is rejected
without ever being fully materialised as a huge buffer. Malformed gzip,
oversized inflate, and payloads that still fail the heartbeat decoder are
counted as rejected and logged with `EBADMSG`; a malicious peer can cost at
most 1 MiB of inflate per message and never gets a panic.

## Measurement and the Honest Bound

The threshold matters as much as the algorithm: a heartbeat with three peers
and short addresses is ~40 bytes, and gzip would grow it. Below 256 bytes we do
not pay the compression attempt at all. Above it, repeated hostnames and ports
compress well — the test payload with 32 peers (about a kilobyte) shrinks
severalfold, and the round-trip test pins exact equality after inflate.

Three counter series tell operators what is actually happening:
`momo_gossip_heartbeat_compressed_total`, `_plain_total`, and `_rejected_total`.
Zero values render when no gossiper is installed, and a panicking provider
falls back to zeros rather than breaking the scrape.

The lesson is reusable: when two protocol versions must coexist, prefer a
channel the old parser already ignores deterministically over a new
negotiation round-trip. A trailer is invisible to the old, unambiguous to the
new, and absent means "old" — which is exactly the default a capability gate
wants.

## References / Dig deeper

- Specification: `openspec/changes/gossip-heartbeat-compression-v1/`
- Sibling posts: [P2P Gossip and SWIM](/blog/posts/016-p2p-gossip-swim/), [Gossip Tunables Without Restart](/blog/posts/102-gossip-tunables-without-restart/), [Phi-Accrual Without Guessing](/blog/posts/103-phi-accrual-without-guessing/)
- Docs: `docs/REFERENCE/P2P.md` (Message Types, Heartbeat Payload, Heartbeat Loop)
- Code: `src/p2p/types.go`, `src/p2p/gossip.go`, `src/server/metrics_exporter.go`, `src/server/daemon_runtime.go`
- Tracking issue: https://github.com/alsotoes/momo/issues/1618
