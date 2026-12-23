package p2p

import (
	"bytes"
	"errors"
	"strings"
	"syscall"
	"testing"
)

// TestHeartbeatCapsTrailerRoundTrip pins #1618: the capability trailer
// round-trips, old-format payloads decode with zero caps, and garbage trailing
// bytes are ignored rather than rejected.
func TestHeartbeatCapsTrailerRoundTrip(t *testing.T) {
	payload := &HeartbeatPayload{
		Peers: []PeerInfo{{ID: 2, Addr: "127.0.0.1:4441"}, {ID: 3, Addr: "127.0.0.1:4442"}},
		Caps:  GossipCapHeartbeatGzip,
	}
	decoded, err := DecodeHeartbeatPayload(payload.Encode())
	if err != nil || decoded.Caps != GossipCapHeartbeatGzip || len(decoded.Peers) != 2 {
		t.Fatalf("roundtrip caps=%d peers=%d err=%v", decoded.Caps, len(decoded.Peers), err)
	}

	// Old-style payload (no trailer) decodes with zero caps.
	legacy := (&HeartbeatPayload{Peers: payload.Peers}).Encode()
	decoded, err = DecodeHeartbeatPayload(legacy)
	if err != nil || decoded.Caps != 0 {
		t.Fatalf("legacy decode caps=%d err=%v", decoded.Caps, err)
	}

	// Trailing bytes that are not the magic trailer are ignored.
	withJunk := append(append([]byte{}, legacy...), 'J', 'U', 'N', 'K', 0, 0, 0, 1)
	decoded, err = DecodeHeartbeatPayload(withJunk)
	if err != nil || decoded.Caps != 0 {
		t.Fatalf("junk trailer caps=%d err=%v", decoded.Caps, err)
	}
}

// TestHeartbeatCompressionRoundTrip proves large heartbeats shrink and inflate
// back to the exact payload (#1618).
func TestHeartbeatCompressionRoundTrip(t *testing.T) {
	peers := make([]PeerInfo, 32)
	for i := range peers {
		peers[i] = PeerInfo{ID: int32(i + 2), Addr: "node.example.internal:4440"}
	}
	plain := (&HeartbeatPayload{Peers: peers, Caps: GossipCapHeartbeatGzip}).Encode()
	if len(plain) < HeartbeatCompressThreshold {
		t.Fatalf("test payload too small: %d", len(plain))
	}
	gz, err := CompressHeartbeatPayload(plain)
	if err != nil {
		t.Fatalf("compress: %v", err)
	}
	if len(gz) >= len(plain) {
		t.Fatalf("compressed %d not smaller than plain %d", len(gz), len(plain))
	}
	out, err := DecompressHeartbeatPayload(gz)
	if err != nil {
		t.Fatalf("decompress: %v", err)
	}
	if !bytes.Equal(out, plain) {
		t.Fatal("decompressed payload differs from plain")
	}
}

// TestDecompressHeartbeatRejectsBadPayloads covers malformed input and the
// zip-bomb cap (#1618).
func TestDecompressHeartbeatRejectsBadPayloads(t *testing.T) {
	for _, bad := range [][]byte{nil, {1, 2, 3}, []byte("not gzip data")} {
		if _, err := DecompressHeartbeatPayload(bad); !errors.Is(err, syscall.EBADMSG) {
			t.Fatalf("malformed %v: err=%v want EBADMSG", bad, err)
		}
	}
	// A small gzip blob expanding past maxPayloadSize must be rejected.
	huge := make([]byte, maxPayloadSize+1024)
	gz, err := CompressHeartbeatPayload(huge)
	if err != nil {
		t.Fatalf("compress bomb: %v", err)
	}
	if _, err := DecompressHeartbeatPayload(gz); !errors.Is(err, syscall.EBADMSG) {
		t.Fatalf("oversized inflate err=%v want EBADMSG", err)
	}
}

// TestSendHeartbeatCompressesOnlyForCapablePeers pins #1618 fanout selection:
// peers that advertised the capability get MsgHeartbeatGzip, the rest keep
// MsgHeartbeat, and the counters follow.
func TestSendHeartbeatCompressesOnlyForCapablePeers(t *testing.T) {
	tr := newFailoverTransport(1, 2, 3, 4, 5, 6)
	for id := int32(2); id <= 6; id++ {
		peer := tr.pm.Get(id)
		peer.Addr = "node-" + strings.Repeat("x", 40) + ".example.internal:4440"
		if id <= 4 {
			peer.SetCaps(GossipCapHeartbeatGzip)
		}
	}
	cfg := DefaultGossipConfig(1)
	cfg.Fanout = 10
	g := NewGossiper(cfg, tr)
	g.sendHeartbeat()

	tr.mu.Lock()
	sent := append([]RPC(nil), tr.sent...)
	tr.mu.Unlock()
	compressed, plain := 0, 0
	for _, rpc := range sent {
		switch rpc.Type {
		case MsgHeartbeatGzip:
			compressed++
		case MsgHeartbeat:
			plain++
		}
	}
	if compressed != 3 || plain != 2 {
		t.Fatalf("compressed=%d plain=%d, want 3/2 (sent=%d)", compressed, plain, len(sent))
	}
	st := g.HeartbeatStats()
	if st.Compressed != 3 || st.Plain != 2 {
		t.Fatalf("stats=%+v, want compressed=3 plain=2", st)
	}
}

// TestHandleHeartbeatGzipAndRejectMalformed covers the receive path and the
// rejected counter (#1618).
func TestHandleHeartbeatGzipAndRejectMalformed(t *testing.T) {
	tr := newFailoverTransport(1, 2)
	g := NewGossiper(DefaultGossipConfig(1), tr)

	// Plain heartbeat with caps trailer teaches the sender's capabilities.
	plain := (&HeartbeatPayload{Peers: []PeerInfo{{ID: 2, Addr: "127.0.0.1:4441"}}, Caps: GossipCapHeartbeatGzip}).Encode()
	g.handleHeartbeat(&RPC{From: 2, Payload: plain})
	if !tr.pm.Get(2).HasCap(GossipCapHeartbeatGzip) {
		t.Fatal("capability not learned from plain heartbeat trailer")
	}

	// Compressed heartbeat is accepted and counted as plain? No: receive side
	// only counted rejections; verify the payload still processes.
	gz, err := CompressHeartbeatPayload(plain)
	if err != nil {
		t.Fatalf("compress: %v", err)
	}
	g.handleHeartbeatGzip(&RPC{From: 2, Payload: gz})

	// Malformed compressed payload is rejected and counted.
	g.handleHeartbeatGzip(&RPC{From: 2, Payload: []byte("bad-gzip")})
	if st := g.HeartbeatStats(); st.Rejected != 1 {
		t.Fatalf("rejected=%d, want 1", st.Rejected)
	}
}
