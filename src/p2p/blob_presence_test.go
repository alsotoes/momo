package p2p

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
	"go.uber.org/goleak"
)

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

// presenceBus routes RPCs between in-process providers.
type presenceBus struct {
	peers map[int32]*BlobPresenceProvider
}

type presenceTransport struct {
	bus  *presenceBus
	self int32
}

func (t *presenceTransport) Listen(string) error               { return nil }
func (t *presenceTransport) Dial(int32, string) (*Peer, error) { return nil, nil }
func (t *presenceTransport) Connect(*Peer) error               { return nil }
func (t *presenceTransport) Consume() <-chan RPC               { return nil }
func (t *presenceTransport) Broadcast(*RPC) int                { return 0 }
func (t *presenceTransport) Peers() *PeerMap                   { return NewPeerMap() }
func (t *presenceTransport) Close() error                      { return nil }
func (t *presenceTransport) Addr() string                      { return "" }

func (t *presenceTransport) Send(peer int32, rpc *RPC) error {
	p := t.bus.peers[peer]
	if p == nil {
		return errors.New("no such peer")
	}
	p.HandleRPC(&RPC{From: t.self, Type: rpc.Type, Payload: rpc.Payload})
	return nil
}

// sinkTransport accepts a request but never answers it.
type sinkTransport struct {
	presenceTransport
}

func (t *sinkTransport) Send(int32, *RPC) error { return nil }

func presenceStore(t *testing.T) *storage.CASStore {
	t.Helper()
	s, err := storage.NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewCASStore: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func seedPresenceBlob(t *testing.T, s *storage.CASStore, payload []byte) string {
	t.Helper()
	hash := common.HashBytes(payload)
	if err := s.Put("obj", hash, int64(len(payload)), "", bytes.NewReader(payload)); err != nil {
		t.Fatalf("Put: %v", err)
	}
	return hash
}

func newPresencePair(t *testing.T) (*BlobPresenceProvider, *BlobPresenceProvider, string) {
	t.Helper()
	local := presenceStore(t)
	remote := presenceStore(t)
	hash := seedPresenceBlob(t, remote, []byte("presence-payload"))
	bus := &presenceBus{peers: map[int32]*BlobPresenceProvider{}}
	self := NewBlobPresenceProvider(1, &presenceTransport{bus: bus, self: 1}, local)
	peer := NewBlobPresenceProvider(2, &presenceTransport{bus: bus, self: 2}, remote)
	bus.peers[1] = self
	bus.peers[2] = peer
	return self, peer, hash
}

func TestBlobPresenceProvider_RoundTrip(t *testing.T) {
	defer goleak.VerifyNone(t)
	self, _, hash := newPresencePair(t)

	got, err := self.HasBlob(t.Context(), 2, hash)
	if err != nil {
		t.Fatalf("HasBlob present: %v", err)
	}
	if !got {
		t.Fatal("peer reported a present blob as absent")
	}

	missing := common.HashBytes([]byte("never stored"))
	got, err = self.HasBlob(t.Context(), 2, missing)
	if err != nil {
		t.Fatalf("HasBlob missing: %v", err)
	}
	if got {
		t.Fatal("peer reported an absent blob as present")
	}
}

func TestBlobPresenceProvider_RejectsEmptyHash(t *testing.T) {
	defer goleak.VerifyNone(t)
	self, _, _ := newPresencePair(t)
	if _, err := self.HasBlob(t.Context(), 2, ""); !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("empty hash: got %v, want EINVAL", err)
	}
}

func TestBlobPresenceProvider_Timeout(t *testing.T) {
	defer goleak.VerifyNone(t)
	store := presenceStore(t)
	// A transport that accepts the request but never answers.
	bus := &presenceBus{peers: map[int32]*BlobPresenceProvider{}}
	self := NewBlobPresenceProvider(1, &sinkTransport{presenceTransport{bus: bus, self: 1}}, store)
	self.Timeout = 50 * time.Millisecond

	if _, err := self.HasBlob(t.Context(), 9, "deadbeef"); !errors.Is(err, syscall.ETIMEDOUT) {
		t.Fatalf("timeout: got %v, want ETIMEDOUT", err)
	}
}

func TestBlobPresenceProvider_NilAndInvalidHash(t *testing.T) {
	defer goleak.VerifyNone(t)
	var nilProvider *BlobPresenceProvider
	if _, err := nilProvider.HasBlob(t.Context(), 1, "x"); !errors.Is(err, syscall.ENOTSUP) {
		t.Fatalf("nil provider: got %v, want ENOTSUP", err)
	}
	self, _, _ := newPresencePair(t)
	if _, err := self.HasBlob(t.Context(), 2, strings.Repeat("a", maxHasBlobHashLen+1)); !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("oversized hash: got %v, want EINVAL", err)
	}
	if _, err := self.HasBlob(t.Context(), 42, "deadbeef"); err == nil {
		t.Fatal("send to unknown peer: want error")
	}
}

func TestBlobPresenceProvider_HandlerRejectsMalformed(t *testing.T) {
	defer goleak.VerifyNone(t)
	self, _, _ := newPresencePair(t)
	tooLong := strings.Repeat("a", maxHasBlobHashLen+1)

	self.HandleRPC(&RPC{From: 2, Type: MsgHasBlob, Payload: []byte("not-json")})
	self.HandleRPC(&RPC{From: 2, Type: MsgHasBlob, Payload: mustJSON(t, hasBlobRequest{Hash: ""})})
	self.HandleRPC(&RPC{From: 2, Type: MsgHasBlob, Payload: mustJSON(t, hasBlobRequest{Hash: tooLong})})
	self.HandleRPC(&RPC{From: 2, Type: MsgHasBlobResponse, Payload: []byte("not-json")})
	// A response for a request this node never issued must be ignored.
	self.HandleRPC(&RPC{From: 2, Type: MsgHasBlobResponse, Payload: mustJSON(t, hasBlobResponse{RequestID: 999, Has: true})})
}

func TestBlobPresenceProvider_ContextCanceled(t *testing.T) {
	defer goleak.VerifyNone(t)
	store := presenceStore(t)
	bus := &presenceBus{peers: map[int32]*BlobPresenceProvider{}}
	self := NewBlobPresenceProvider(1, &sinkTransport{presenceTransport{bus: bus, self: 1}}, store)
	self.Timeout = 5 * time.Second

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := self.HasBlob(ctx, 9, "deadbeef"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: got %v, want context.Canceled", err)
	}
}
