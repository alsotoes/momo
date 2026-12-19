package p2p

import (
	"errors"
	"strings"
	"syscall"
	"testing"
)

func TestCacheAdvertisementRoundTripAndBounds(t *testing.T) {
	h1 := strings.Repeat("a", 64)
	h2 := strings.Repeat("b", 64)
	data := EncodeCacheAdvertisement([]string{h1, h2})
	got, err := DecodeCacheAdvertisement(data)
	if err != nil || len(got) != 2 || got[0] != h1 || got[1] != h2 {
		t.Fatalf("roundtrip got %v err %v", got, err)
	}
	// Max 8 hashes: extra entries are truncated by encoder.
	many := make([]string, 20)
	for i := range many {
		many[i] = strings.Repeat("0123456789abcdef"[i%16:i%16+1], 64)
	}
	if got, err := DecodeCacheAdvertisement(EncodeCacheAdvertisement(many)); err != nil || len(got) != CacheAdvertisementMaxHashes {
		t.Fatalf("max count = %d err %v", len(got), err)
	}
	bad := [][]byte{
		nil,
		{1},
		{9, 'a'},
		append([]byte{1}, []byte(strings.Repeat("z", 64))...),
		append([]byte{1}, []byte(strings.Repeat("a", 63))...),
	}
	for _, b := range bad {
		if _, err := DecodeCacheAdvertisement(b); err == nil || !errors.Is(err, syscall.EBADMSG) {
			t.Errorf("bad payload len=%d: err=%v want EBADMSG", len(b), err)
		}
	}
	// Peer cache accessor copies safely.
	p := NewPeer(1, "127.0.0.1:0")
	p.SetCache([]string{h1})
	got = p.CachedHashes()
	if len(got) != 1 || got[0] != h1 {
		t.Fatalf("peer cache = %v", got)
	}
}

func TestDrainStateEncodeDecode(t *testing.T) {
	for _, want := range []bool{false, true} {
		got, err := DecodeDrainState(EncodeDrainState(want))
		if err != nil || got != want {
			t.Fatalf("drain roundtrip got %v err %v", got, err)
		}
	}
	for _, bad := range [][]byte{nil, {}, {2}, {1, 0}} {
		if _, err := DecodeDrainState(bad); err == nil || !errors.Is(err, syscall.EBADMSG) {
			t.Errorf("bad drain payload %v: %v", bad, err)
		}
	}
}

func TestGossipDrainBroadcastAndObserve(t *testing.T) {
	tr := newFailoverTransport(1, 2)
	g := NewGossiper(DefaultGossipConfig(1), tr)
	g.SetDrainProvider(func() bool { return true })
	var observedPeer int32 = -1
	var observed bool
	g.SetDrainObserver(func(peerID int32, draining bool) { observedPeer = peerID; observed = draining })
	peer := tr.pm.Get(2)
	g.broadcastLoad([]*Peer{peer})
	tr.mu.Lock()
	sent := len(tr.sent)
	last := tr.sent[len(tr.sent)-1]
	tr.mu.Unlock()
	if sent == 0 || last.Type != MsgDrain {
		t.Fatalf("expected MsgDrain broadcast, sent=%d", sent)
	}
	g.handleDrain(&RPC{From: 2, Payload: EncodeDrainState(true)})
	if observedPeer != 2 || !observed {
		t.Fatalf("observer got peer=%d draining=%v", observedPeer, observed)
	}
	// Malformed payload is ignored without panicking.
	g.handleDrain(&RPC{From: 2, Payload: []byte{9}})
}

func TestPlacementFingerprintWireBounds(t *testing.T) {
	fp := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	wire, err := EncodePlacementFingerprint(fp)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	got, err := DecodePlacementFingerprint(wire)
	if err != nil || got != fp {
		t.Fatalf("decode got=%q err=%v", got, err)
	}
	if _, err := EncodePlacementFingerprint(""); err == nil {
		t.Fatal("empty encode must fail")
	}
	if _, err := DecodePlacementFingerprint(make([]byte, PlacementFingerprintMaxLen+1)); err == nil {
		t.Fatal("oversized decode must fail")
	}
	info, err := DecodePlacementInfo([]byte("fp|42"))
	if err != nil || info.Fingerprint != "fp" || info.Epoch != 42 {
		t.Fatalf("info=%+v err=%v", info, err)
	}
	for _, bad := range [][]byte{[]byte("fp|"), []byte("|1"), []byte("fp|bad")} {
		if _, err := DecodePlacementInfo(bad); err == nil {
			t.Fatalf("bad payload %q should fail", bad)
		}
	}
}

func TestGossipPlacementProviderObserverAndHandler(t *testing.T) {
	tr := newFailoverTransport(1, 2)
	g := NewGossiper(DefaultGossipConfig(1), tr)
	g.SetPlacementProvider(func() PlacementInfo { return PlacementInfo{Fingerprint: "fingerprint-a", Epoch: 7} })
	var gotPeer int32 = -1
	var gotFP string
	g.SetPlacementObserver(func(peerID int32, info PlacementInfo) { gotPeer, gotFP = peerID, info.Fingerprint })
	g.broadcastLoad([]*Peer{tr.pm.Get(2)})
	tr.mu.Lock()
	last := tr.sent[len(tr.sent)-1]
	tr.mu.Unlock()
	if last.Type != MsgPlacement || string(last.Payload) != "fingerprint-a|7" {
		t.Fatalf("placement advert=%+v payload=%q", last.Type, last.Payload)
	}
	g.handlePlacement(&RPC{From: 2, Payload: []byte("fingerprint-b|8")})
	if gotPeer != 2 || gotFP != "fingerprint-b" {
		t.Fatalf("observer got peer=%d fp=%q", gotPeer, gotFP)
	}
	g.handlePlacement(&RPC{From: 2, Payload: nil}) // malformed ignored
}
