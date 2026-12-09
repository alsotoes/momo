package p2p

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
)

// maxHasBlobHashLen bounds the hash a peer may ask about. Content hashes are
// SHA-256 hex (64 chars); the extra room covers other encodings without letting
// a hostile peer push unbounded strings (Rule 35).
const maxHasBlobHashLen = 128

// defaultBlobProbeTimeout bounds a HasBlob round trip. Probes run inside the
// low-frequency rebalance loop, so a slow peer must not stall the cycle.
const defaultBlobProbeTimeout = 5 * time.Second

// hasBlobRequest asks a peer whether it physically holds a blob (#1260).
type hasBlobRequest struct {
	RequestID uint64 `json:"request_id"`
	Hash      string `json:"hash"`
}

// hasBlobResponse answers a hasBlobRequest. Has is false on any local error so
// a caller never treats an unreadable blob as present.
type hasBlobResponse struct {
	RequestID uint64 `json:"request_id"`
	Has       bool   `json:"has"`
	Error     string `json:"error,omitempty"`
}

// BlobPresenceProvider answers and issues HasBlob probes over the P2P transport
// (R11, #1260). It lets a rebalance pass learn the live replica set of a blob
// without moving bytes, so failure-domain concentration can be detected from
// ground truth instead of stale placement records.
type BlobPresenceProvider struct {
	localID   int32
	transport Transport
	store     *storage.CASStore

	pendingMu sync.Mutex
	pending   map[uint64]chan bool
	nextID    atomic.Uint64

	// Timeout overrides defaultBlobProbeTimeout; zero keeps the default.
	Timeout time.Duration
}

// NewBlobPresenceProvider creates a provider for this node.
func NewBlobPresenceProvider(localID int32, transport Transport, store *storage.CASStore) *BlobPresenceProvider {
	return &BlobPresenceProvider{
		localID:   localID,
		transport: transport,
		store:     store,
		pending:   make(map[uint64]chan bool),
	}
}

// HasBlob reports whether peer physically holds hash. It never transfers blob
// bytes; a transport error, timeout, or canceled context is returned as an
// error so the caller can treat the location as unknown rather than absent.
func (p *BlobPresenceProvider) HasBlob(ctx context.Context, peer int32, hash string) (has bool, err error) {
	defer common.RecoverErr("BlobPresence.HasBlob", &err)
	if p == nil || p.transport == nil {
		return false, fmt.Errorf("blob presence provider not configured: %w", syscall.ENOTSUP)
	}
	if hash == "" || len(hash) > maxHasBlobHashLen {
		return false, fmt.Errorf("invalid blob hash length %d: %w", len(hash), syscall.EINVAL)
	}

	requestID := p.nextID.Add(1)
	ch := make(chan bool, 1)
	p.pendingMu.Lock()
	p.pending[requestID] = ch
	p.pendingMu.Unlock()
	defer func() {
		p.pendingMu.Lock()
		delete(p.pending, requestID)
		p.pendingMu.Unlock()
	}()

	payload, _ := json.Marshal(&hasBlobRequest{RequestID: requestID, Hash: hash})
	if serr := p.transport.Send(peer, &RPC{Type: MsgHasBlob, Payload: payload}); serr != nil {
		return false, fmt.Errorf("send HasBlob to peer %d: %w", peer, serr)
	}

	timeout := p.Timeout
	if timeout <= 0 {
		timeout = defaultBlobProbeTimeout
	}
	select {
	case present := <-ch:
		return present, nil
	case <-ctx.Done():
		return false, ctx.Err()
	case <-time.After(timeout):
		return false, fmt.Errorf("timeout probing blob presence on peer %d: %w", peer, syscall.ETIMEDOUT)
	}
}

// HandleRPC dispatches HasBlob traffic. Called by the gossiper consumer loop.
func (p *BlobPresenceProvider) HandleRPC(rpc *RPC) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("BlobPresence HandleRPC panic recovered: %v (errno=%d)", r, syscall.EIO)
		}
	}()
	switch rpc.Type {
	case MsgHasBlob:
		p.handleHasBlob(rpc)
	case MsgHasBlobResponse:
		p.handleHasBlobResponse(rpc)
	}
}

func (p *BlobPresenceProvider) handleHasBlob(rpc *RPC) {
	var req hasBlobRequest
	if err := json.Unmarshal(rpc.Payload, &req); err != nil || req.Hash == "" || len(req.Hash) > maxHasBlobHashLen {
		log.Printf("BlobPresence: rejected HasBlob from peer %d (errno=%d)", rpc.From, syscall.EBADMSG)
		return
	}
	reply := &hasBlobResponse{RequestID: req.RequestID}
	exists, err := p.store.BlobExists(req.Hash)
	if err != nil {
		reply.Error = err.Error()
	} else {
		reply.Has = exists
	}
	payload, _ := json.Marshal(reply)
	_ = p.transport.Send(rpc.From, &RPC{Type: MsgHasBlobResponse, Payload: payload})
}

func (p *BlobPresenceProvider) handleHasBlobResponse(rpc *RPC) {
	var reply hasBlobResponse
	if err := json.Unmarshal(rpc.Payload, &reply); err != nil {
		log.Printf("BlobPresence: failed to decode HasBlobResponse from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}
	p.pendingMu.Lock()
	ch, ok := p.pending[reply.RequestID]
	p.pendingMu.Unlock()
	if !ok {
		return
	}
	select {
	case ch <- reply.Has:
	default:
	}
}
