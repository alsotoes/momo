package p2p

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/storage"
)

const (
	// MetadataRPCTTL is the TTL for cached metadata responses.
	MetadataRPCTTL = 60 * time.Second
	// MetadataRPCTimeout is the default per-call timeout for metadata RPCs.
	MetadataRPCTimeout = 5 * time.Second
)

// PutMetadataArgs is the payload for a PutMetadata RPC request.
type PutMetadataArgs struct {
	Name             string
	Hash             string
	Size             int64
	RemotePath       string
	S3Headers        map[string]string
	DataReplicas     []int32
	MetadataReplicas []int32
	ShardKey         string
	VectorClock      []uint64
	Checksum         uint32
}

// PutMetadataReply is the payload for a PutMetadata RPC response.
type PutMetadataReply struct {
	Success        bool
	ExistingVClock []uint64
	Error          string
}

// ResolveMetadataArgs is the payload for a ResolveMetadata RPC request.
type ResolveMetadataArgs struct {
	// RequestID correlates the reply with the waiting read.
	RequestID uint64
	Name      string
	ShardKey  string
}

// ResolveMetadataReply is the payload for a ResolveMetadata RPC response.
type ResolveMetadataReply struct {
	// RequestID echoes the read's correlation ID.
	RequestID        uint64
	Hash             string
	Size             int64
	RemotePath       string
	S3Headers        map[string]string
	DataReplicas     []int32
	MetadataReplicas []int32
	ShardKey         string
	DeletedAt        time.Time
	VectorClock      []uint64
	Checksum         uint32
	Error            string
	ModTime          int64
}

// ReplicateMetadataArgs is the payload for a ReplicateMetadata RPC request.
type ReplicateMetadataArgs struct {
	// RequestID correlates the reply with the waiting quorum call.
	RequestID uint64
	ShardKey  string
	Meta      map[string]interface{} // ObjectMeta fields as JSON
}

// ReplicateMetadataReply is the payload for a ReplicateMetadata RPC response.
type ReplicateMetadataReply struct {
	RequestID uint64
	Success   bool
	Error     string
}

// ReplicateVersionArgs is the payload for a ReplicateVersion RPC request
// (R10 follow-up, #1233): one version record plus the bucket's versioning
// status, so a replica can answer version queries without extra round trips.
// DeleteMetadataArgs is the payload for a metadata tombstone RPC.
type DeleteMetadataArgs struct {
	RequestID uint64
	ShardKey  string
	Name      string
}

// DeleteMetadataReply is the payload for a metadata tombstone response.
type DeleteMetadataReply struct {
	RequestID uint64
	Success   bool
	Error     string
}

type ReplicateVersionArgs struct {
	RequestID        uint64
	Bucket           string
	Key              string
	Record           storage.VersionRecord
	VersioningStatus string
}

// ReplicateVersionReply is the payload for a ReplicateVersion RPC response.
type ReplicateVersionReply struct {
	RequestID uint64
	Success   bool
	Error     string
}

// Encode/Decode functions for the payloads.

func EncodePutMetadataArgs(args *PutMetadataArgs) ([]byte, error) {
	data, err := json.Marshal(args)
	return data, err
}

func DecodePutMetadataArgs(data []byte) (*PutMetadataArgs, error) {
	var args PutMetadataArgs
	err := json.Unmarshal(data, &args)
	return &args, err
}

func EncodePutMetadataReply(reply *PutMetadataReply) ([]byte, error) {
	return json.Marshal(reply)
}

func DecodePutMetadataReply(data []byte) (*PutMetadataReply, error) {
	var reply PutMetadataReply
	err := json.Unmarshal(data, &reply)
	return &reply, err
}

func EncodeResolveMetadataArgs(args *ResolveMetadataArgs) ([]byte, error) {
	return json.Marshal(args)
}

func DecodeResolveMetadataArgs(data []byte) (*ResolveMetadataArgs, error) {
	var args ResolveMetadataArgs
	err := json.Unmarshal(data, &args)
	return &args, err
}

func EncodeResolveMetadataReply(reply *ResolveMetadataReply) ([]byte, error) {
	return json.Marshal(reply)
}

func DecodeResolveMetadataReply(data []byte) (*ResolveMetadataReply, error) {
	var reply ResolveMetadataReply
	err := json.Unmarshal(data, &reply)
	return &reply, err
}

func EncodeReplicateMetadataArgs(args *ReplicateMetadataArgs) ([]byte, error) {
	return json.Marshal(args)
}

func DecodeReplicateMetadataArgs(data []byte) (*ReplicateMetadataArgs, error) {
	var args ReplicateMetadataArgs
	err := json.Unmarshal(data, &args)
	return &args, err
}

// EncodeDeleteMetadataArgs encodes a tombstone request.
func EncodeDeleteMetadataArgs(args *DeleteMetadataArgs) ([]byte, error) {
	return json.Marshal(args)
}

// DecodeDeleteMetadataArgs decodes a tombstone request.
func DecodeDeleteMetadataArgs(data []byte) (*DeleteMetadataArgs, error) {
	var args DeleteMetadataArgs
	if err := json.Unmarshal(data, &args); err != nil {
		return nil, err
	}
	return &args, nil
}

// EncodeDeleteMetadataReply encodes a tombstone response.
func EncodeDeleteMetadataReply(reply *DeleteMetadataReply) ([]byte, error) {
	return json.Marshal(reply)
}

// DecodeDeleteMetadataReply decodes a tombstone response.
func DecodeDeleteMetadataReply(data []byte) (*DeleteMetadataReply, error) {
	var reply DeleteMetadataReply
	if err := json.Unmarshal(data, &reply); err != nil {
		return nil, err
	}
	return &reply, nil
}

func EncodeReplicateMetadataReply(reply *ReplicateMetadataReply) ([]byte, error) {
	return json.Marshal(reply)
}

func DecodeReplicateMetadataReply(data []byte) (*ReplicateMetadataReply, error) {
	var reply ReplicateMetadataReply
	err := json.Unmarshal(data, &reply)
	return &reply, err
}

// Encode/Decode for the version replication payloads.

func EncodeReplicateVersionArgs(args *ReplicateVersionArgs) ([]byte, error) {
	return json.Marshal(args)
}

func DecodeReplicateVersionArgs(data []byte) (*ReplicateVersionArgs, error) {
	var args ReplicateVersionArgs
	err := json.Unmarshal(data, &args)
	return &args, err
}

func EncodeReplicateVersionReply(reply *ReplicateVersionReply) ([]byte, error) {
	return json.Marshal(reply)
}

func DecodeReplicateVersionReply(data []byte) (*ReplicateVersionReply, error) {
	var reply ReplicateVersionReply
	err := json.Unmarshal(data, &reply)
	return &reply, err
}

// MetadataRPCProvider handles distributed metadata RPCs.
type MetadataRPCProvider struct {
	localID   int32
	transport Transport
	ring      *Ring
	store     *storage.CASStore

	nextRequestID atomic.Uint64
	pendingMu     sync.Mutex
	pending       map[uint64]*pendingMetadata

	// versionPending correlates ReplicateVersion replies by request ID.
	versionPendingMu sync.Mutex
	versionPending   map[uint64]chan *ReplicateVersionReply

	// replicaPending correlates ReplicateMetadata replies by request ID so a
	// quorum write cannot be woken by an unrelated peer's response.
	replicaPendingMu sync.Mutex
	replicaPending   map[uint64]chan *ReplicateMetadataReply

	// deletePending correlates metadata tombstone replies by request ID.
	deletePendingMu sync.Mutex
	deletePending   map[uint64]chan *DeleteMetadataReply

	// resolvePending correlates metadata read replies by request ID.
	resolvePendingMu sync.Mutex
	resolvePending   map[uint64]chan *ResolveMetadataReply

	// RPCTimeout bounds a request/response call; zero means MetadataRPCTimeout.
	// Per-instance so tests can shorten it without racing a shared global.
	RPCTimeout time.Duration

	// quorumOverride is the configured metadata write/delete quorum (0 = strict
	// majority of the replica set), from [momofs] metadata_quorum (#1323).
	quorumOverride int
	// readConsistency is the metadata read policy (#1443): any|quorum|all.
	readMu          sync.RWMutex
	readConsistency string
	// splitPolicy controls dynamic metadata shard splitting (#1452).
	splitPolicy SplitPolicy

	// replayMu guards replaying: per-peer in-flight guard so the ALIVE hook and
	// periodic sweep cannot interleave duplicate hint replays (#1446).
	replayMu  sync.Mutex
	replaying map[int32]struct{}
}

type pendingMetadata struct {
	responses chan *MetadataResponse
	expected  int
	quorum    int
	timeout   time.Duration
}

type MetadataResponse struct {
	From  int32
	Reply interface{} // PutMetadataReply, ResolveMetadataReply, or ReplicateMetadataReply
	Error error
}

// NewMetadataRPCProvider creates a new MetadataRPCProvider.
func NewMetadataRPCProvider(localID int32, transport Transport, ring *Ring, store *storage.CASStore) *MetadataRPCProvider {
	return &MetadataRPCProvider{
		localID:        localID,
		transport:      transport,
		ring:           ring,
		store:          store,
		pending:        make(map[uint64]*pendingMetadata),
		versionPending: make(map[uint64]chan *ReplicateVersionReply),
		replicaPending: make(map[uint64]chan *ReplicateMetadataReply),
		deletePending:  make(map[uint64]chan *DeleteMetadataReply),
		resolvePending: make(map[uint64]chan *ResolveMetadataReply),
		RPCTimeout:     MetadataRPCTimeout,
	}
}

// SetReadConsistency configures the metadata read quorum policy (#1443).
func (m *MetadataRPCProvider) SetReadConsistency(mode string) error {
	if mode == "" {
		mode = "any"
	}
	switch mode {
	case "any", "quorum", "all":
	default:
		return fmt.Errorf("invalid metadata read consistency %q: %w", mode, syscall.EINVAL)
	}
	m.readMu.Lock()
	m.readConsistency = mode
	m.readMu.Unlock()
	return nil
}

// SetSplitPolicy configures dynamic metadata shard splitting (#1452).
func (m *MetadataRPCProvider) SetSplitPolicy(p SplitPolicy) {
	m.readMu.Lock()
	m.splitPolicy = p
	m.readMu.Unlock()
}

// MaybeSplitShards checks the object count threshold and triggers/aborts a
// versioned shard split; dry-run only reports the plan.
func (m *MetadataRPCProvider) MaybeSplitShards(objects int64) (SplitPlan, bool, error) {
	m.readMu.RLock()
	p := m.splitPolicy
	m.readMu.RUnlock()
	return m.ring.MaybeSplit(objects, p)
}

// MigrationStatus reports split state and verification result (#1519).
func (m *MetadataRPCProvider) MigrationStatus() (SplitPlan, error) {
	state := m.ring.SplitState()
	if !state.Migrating {
		return state, nil
	}
	return state, m.ring.VerifySplit()
}

// AutoCompleteSplit commits a verified migration when enabled by policy (#1519).
func (m *MetadataRPCProvider) AutoCompleteSplit() (bool, error) {
	m.readMu.RLock()
	auto := m.splitPolicy.AutoComplete
	m.readMu.RUnlock()
	if !auto || !m.ring.Migrating() {
		return false, nil
	}
	return m.ring.CompleteIfVerified()
}

// replicasForKey returns the write/read replica set, using the union of old
// and pending rings while a shard split migration is in progress (#1452).
func (m *MetadataRPCProvider) replicasForKey(shardKey string) []int32 {
	if m.ring.Migrating() {
		return m.ring.MigrationReplicas(shardKey, m.ring.ReplicationFactor())
	}
	return m.ring.Replicas(shardKey, m.ring.ReplicationFactor())
}

// SetWriteQuorum configures how many replicas must acknowledge a metadata write
// or delete. Zero (the default) means a majority of the replica set. Values are
// clamped to the replica count so a misconfiguration cannot make every write
// fail (#1323).
func (m *MetadataRPCProvider) SetWriteQuorum(n int) {
	if n < 0 {
		n = 0
	}
	m.quorumOverride = n
}

// writeQuorum is the acknowledgement count required for a replica set of the
// given size, honouring the configured override.
func (m *MetadataRPCProvider) writeQuorum(replicas int) int {
	if replicas <= 1 {
		return 1
	}
	if q := m.quorumOverride; q > 0 {
		if q > replicas {
			return replicas
		}
		return q
	}
	return majorityQuorum(replicas)
}

// HandleRPC dispatches metadata RPCs. Called by the Gossiper's consumer loop.
func (m *MetadataRPCProvider) HandleRPC(rpc *RPC) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("MetadataRPCProvider HandleRPC panic recovered: %v (errno=%d)", r, syscall.EIO)
		}
	}()
	switch rpc.Type {
	case MsgPutMetadata:
		m.handlePutMetadata(rpc)
	case MsgPutMetadataResponse:
		m.handlePutMetadataResponse(rpc)
	case MsgResolveMetadata:
		m.handleResolveMetadata(rpc)
	case MsgResolveMetadataResponse:
		m.handleResolveMetadataResponse(rpc)
	case MsgReplicateMetadata:
		m.handleReplicateMetadata(rpc)
	case MsgReplicateMetadataResponse:
		m.handleReplicateMetadataResponse(rpc)
	case MsgDeleteMetadata:
		m.handleDeleteMetadata(rpc)
	case MsgDeleteMetadataResponse:
		m.handleDeleteMetadataResponse(rpc)
	case MsgReplicateVersion:
		m.handleReplicateVersion(rpc)
	case MsgReplicateVersionResponse:
		m.handleReplicateVersionResponse(rpc)
	}
}

// handlePutMetadata processes an incoming PutMetadata request.
func (m *MetadataRPCProvider) handlePutMetadata(rpc *RPC) {
	args, err := DecodePutMetadataArgs(rpc.Payload)
	if err != nil {
		log.Printf("MetadataRPC: failed to decode PutMetadata from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}

	// Write metadata with distributed fields
	err = m.store.PutWithMetadata(
		args.Name,
		args.Hash,
		args.Size,
		args.RemotePath,
		nil, // content is nil for metadata-only RPC; blob written separately
		storage.MetadataFields{
			VectorClock:      args.VectorClock,
			ShardKey:         args.ShardKey,
			MetadataReplicas: args.MetadataReplicas,
		},
	)
	reply := &PutMetadataReply{Success: err == nil}
	if err != nil {
		reply.Error = err.Error()
	}
	payload, _ := EncodePutMetadataReply(reply)
	m.transport.Send(rpc.From, &RPC{
		Type:    MsgPutMetadataResponse,
		Payload: payload,
	})
}

// handlePutMetadataResponse processes a response to our PutMetadata request.
func (m *MetadataRPCProvider) handlePutMetadataResponse(rpc *RPC) {
	reply, err := DecodePutMetadataReply(rpc.Payload)
	if err != nil {
		log.Printf("MetadataRPC: failed to decode PutMetadataResponse from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}
	m.completePending(rpc.From, reply, err)
}

// handleResolveMetadata processes an incoming ResolveMetadata request.
func (m *MetadataRPCProvider) handleResolveMetadata(rpc *RPC) {
	args, err := DecodeResolveMetadataArgs(rpc.Payload)
	if err != nil {
		log.Printf("MetadataRPC: failed to decode ResolveMetadata from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}

	// Read the full local record: the vector clock is what lets the reader
	// order concurrent writes (Phase 3).
	meta, err := m.store.GetDistributedMeta(args.Name)
	reply := &ResolveMetadataReply{RequestID: args.RequestID}
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			reply.Error = "not found"
		} else {
			reply.Error = err.Error()
		}
	} else {
		reply.Hash = meta.Hash
		reply.Size = meta.Size
		reply.RemotePath = meta.RemotePath
		reply.VectorClock = meta.VectorClock
		reply.ShardKey = meta.ShardKey
		reply.MetadataReplicas = meta.MetadataReplicas
		reply.ModTime = meta.ModTime
	}
	payload, _ := EncodeResolveMetadataReply(reply)
	m.transport.Send(rpc.From, &RPC{
		Type:    MsgResolveMetadataResponse,
		Payload: payload,
	})
}

// handleResolveMetadataResponse processes a response to our ResolveMetadata request.
func (m *MetadataRPCProvider) handleResolveMetadataResponse(rpc *RPC) {
	reply, err := DecodeResolveMetadataReply(rpc.Payload)
	if err != nil {
		log.Printf("MetadataRPC: failed to decode ResolveMetadataResponse from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}
	m.resolvePendingMu.Lock()
	ch, ok := m.resolvePending[reply.RequestID]
	m.resolvePendingMu.Unlock()
	if !ok {
		return
	}
	select {
	case ch <- reply:
	default:
	}
}

// handleReplicateMetadata processes an incoming ReplicateMetadata request.
func (m *MetadataRPCProvider) handleReplicateMetadata(rpc *RPC) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in handleReplicateMetadata: %v (errno=%d)", r, syscall.EIO)
		}
	}()
	args, err := DecodeReplicateMetadataArgs(rpc.Payload)
	if err != nil {
		log.Printf("MetadataRPC: failed to decode ReplicateMetadata from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}

	fields := decodeReplicaMetadata(args.Meta)
	if fields.name == "" || fields.hash == "" {
		// Fail closed: a replica must never store a nameless record, which would
		// be unreachable and invisible to listing.
		m.replyReplicaMetadata(rpc, args.RequestID, false, "replica metadata missing name or hash")
		log.Printf("MetadataRPC: rejected metadata replica from peer %d: missing name or hash (errno=%d)", rpc.From, syscall.EBADMSG)
		return
	}

	err = m.store.PutWithMetadata(
		fields.name,
		fields.hash,
		fields.size,
		fields.remotePath,
		nil,
		storage.MetadataFields{
			VectorClock:      fields.vectorClock,
			ShardKey:         fields.shardKey,
			MetadataReplicas: fields.metadataReplicas,
		},
	)
	if err != nil {
		m.replyReplicaMetadata(rpc, args.RequestID, false, err.Error())
		return
	}
	m.replyReplicaMetadata(rpc, args.RequestID, true, "")
}

func (m *MetadataRPCProvider) replyReplicaMetadata(rpc *RPC, requestID uint64, success bool, errMsg string) {
	reply := &ReplicateMetadataReply{RequestID: requestID, Success: success, Error: errMsg}
	payload, _ := EncodeReplicateMetadataReply(reply)
	_ = m.transport.Send(rpc.From, &RPC{Type: MsgReplicateMetadataResponse, Payload: payload})
}

type replicaMetadataFields struct {
	name             string
	hash             string
	size             int64
	remotePath       string
	shardKey         string
	vectorClock      []uint64
	metadataReplicas []int32
}

func decodeReplicaMetadata(meta map[string]interface{}) replicaMetadataFields {
	if meta == nil {
		return replicaMetadataFields{}
	}
	return replicaMetadataFields{
		name:             metaStringField(meta, "Name"),
		hash:             metaStringField(meta, "Hash"),
		size:             int64(metaFloatField(meta, "Size")),
		remotePath:       metaStringField(meta, "RemotePath"),
		shardKey:         metaStringField(meta, "ShardKey"),
		vectorClock:      metaUint64Slice(meta, "VectorClock"),
		metadataReplicas: metaInt32Slice(meta, "MetadataReplicas"),
	}
}

func metaStringField(meta map[string]interface{}, key string) string {
	v, ok := meta[key].(string)
	if !ok {
		return ""
	}
	return v
}

func metaFloatField(meta map[string]interface{}, key string) float64 {
	v, ok := meta[key].(float64)
	if !ok {
		return 0
	}
	return v
}

func metaRawSliceField(meta map[string]interface{}, key string) []interface{} {
	v, ok := meta[key].([]interface{})
	if !ok {
		return nil
	}
	return v
}

func metaUint64Slice(meta map[string]interface{}, key string) []uint64 {
	raw := metaRawSliceField(meta, key)
	if raw == nil {
		return nil
	}
	out := make([]uint64, len(raw))
	for i, val := range raw {
		if f, ok := val.(float64); ok {
			out[i] = uint64(f)
		}
	}
	return out
}

func metaInt32Slice(meta map[string]interface{}, key string) []int32 {
	raw := metaRawSliceField(meta, key)
	if raw == nil {
		return nil
	}
	out := make([]int32, len(raw))
	for i, val := range raw {
		if f, ok := val.(float64); ok {
			out[i] = int32(f)
		}
	}
	return out
}

// handleReplicateMetadataResponse processes a response to our ReplicateMetadata request.
func (m *MetadataRPCProvider) handleReplicateMetadataResponse(rpc *RPC) {
	reply, err := DecodeReplicateMetadataReply(rpc.Payload)
	if err != nil {
		log.Printf("MetadataRPC: failed to decode ReplicateMetadataResponse from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}
	m.replicaPendingMu.Lock()
	ch, ok := m.replicaPending[reply.RequestID]
	m.replicaPendingMu.Unlock()
	if !ok {
		return
	}
	select {
	case ch <- reply:
	default:
	}
}

// handleDeleteMetadata applies a tombstone received from a peer.
func (m *MetadataRPCProvider) handleDeleteMetadata(rpc *RPC) {
	args, err := DecodeDeleteMetadataArgs(rpc.Payload)
	if err != nil {
		log.Printf("MetadataRPC: failed to decode DeleteMetadata from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}
	reply := &DeleteMetadataReply{RequestID: args.RequestID, Success: true}
	if args.Name == "" {
		reply.Success = false
		reply.Error = "tombstone missing name"
		log.Printf("MetadataRPC: rejected tombstone from peer %d: missing name (errno=%d)", rpc.From, syscall.EBADMSG)
	} else if derr := m.store.DeleteReplica(args.Name); derr != nil {
		reply.Success = false
		reply.Error = derr.Error()
	}
	payload, _ := EncodeDeleteMetadataReply(reply)
	_ = m.transport.Send(rpc.From, &RPC{Type: MsgDeleteMetadataResponse, Payload: payload})
}

// handleDeleteMetadataResponse wakes the caller waiting on this request.
func (m *MetadataRPCProvider) handleDeleteMetadataResponse(rpc *RPC) {
	reply, err := DecodeDeleteMetadataReply(rpc.Payload)
	if err != nil {
		log.Printf("MetadataRPC: failed to decode DeleteMetadataResponse from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}
	m.deletePendingMu.Lock()
	ch, ok := m.deletePending[reply.RequestID]
	m.deletePendingMu.Unlock()
	if !ok {
		return
	}
	select {
	case ch <- reply:
	default:
	}
}

// deleteToPeer sends one tombstone and waits for its acknowledgement.
func (m *MetadataRPCProvider) deleteToPeer(peer int32, args *DeleteMetadataArgs) error {
	requestID := m.nextRequestID.Add(1)
	call := *args
	call.RequestID = requestID
	ch := make(chan *DeleteMetadataReply, 1)
	m.deletePendingMu.Lock()
	m.deletePending[requestID] = ch
	m.deletePendingMu.Unlock()
	defer func() {
		m.deletePendingMu.Lock()
		delete(m.deletePending, requestID)
		m.deletePendingMu.Unlock()
	}()

	payload, err := EncodeDeleteMetadataArgs(&call)
	if err != nil {
		return fmt.Errorf("encode tombstone: %w", err)
	}
	if serr := m.transport.Send(peer, &RPC{Type: MsgDeleteMetadata, Payload: payload}); serr != nil {
		return fmt.Errorf("send tombstone to peer %d: %w", peer, serr)
	}
	select {
	case reply := <-ch:
		if !reply.Success {
			return fmt.Errorf("peer %d rejected tombstone: %s: %w", peer, reply.Error, syscall.EIO)
		}
		return nil
	case <-time.After(m.rpcTimeout()):
		return fmt.Errorf("timeout deleting metadata on peer %d: %w", peer, syscall.ETIMEDOUT)
	}
}

// DeleteMetadata fans a tombstone out to the shard's replica set and waits for
// a quorum (R6 v2, #1142). Without this, a deleted object keeps its metadata on
// the other replicas and can be served again from those nodes.
func (m *MetadataRPCProvider) DeleteMetadata(name string) error {
	if name == "" {
		return fmt.Errorf("empty metadata name: %w", syscall.EINVAL)
	}
	shardKey := ShardKey(name)
	replicas := m.replicasForKey(shardKey)
	if len(replicas) == 0 {
		return fmt.Errorf("no replicas for shard %q: %w", shardKey, syscall.ENOTSUP)
	}
	need := m.writeQuorum(len(replicas))
	acks := 0
	if m.isLocalReplica(replicas) {
		if err := m.store.DeleteReplica(name); err != nil {
			log.Printf("AUDIT: local tombstone failed for %q: %v", name, err)
		} else {
			acks++
		}
	}
	args := &DeleteMetadataArgs{ShardKey: shardKey, Name: name}
	encodedArgs, encErr := EncodeDeleteMetadataArgs(args)
	if encErr != nil {
		return fmt.Errorf("encode tombstone args: %w", encErr)
	}
	remote := make([]int32, 0, len(replicas))
	for _, id := range replicas {
		if id != m.localID {
			remote = append(remote, id)
		}
	}
	type sendResult struct {
		peer int32
		err  error
	}
	results := make(chan sendResult, len(remote))
	for _, peer := range remote {
		go func(p int32) { results <- sendResult{peer: p, err: m.deleteSafely(p, args)} }(peer)
	}
	for i := 0; i < len(remote); i++ {
		res := <-results
		if res.err != nil {
			log.Printf("AUDIT: tombstone to peer %d failed: %v", res.peer, res.err)
			m.storeMetadataHint(res.peer, name, metadataHintKindDelete, encodedArgs)
			continue
		}
		acks++
	}
	if acks < need {
		return fmt.Errorf("metadata delete quorum not reached (%d/%d, need %d): %w", acks, len(replicas), need, syscall.EIO)
	}
	return nil
}

// deleteSafely wraps one tombstone send with recovery (Rule 37).
func (m *MetadataRPCProvider) deleteSafely(peer int32, args *DeleteMetadataArgs) (err error) {
	defer common.RecoverErrWith("MetadataRPC.deleteToPeer", syscall.EIO, &err)
	return m.deleteToPeer(peer, args)
}

// Adaptive RPC timeout bounds (Phase 4 of adaptive-thresholds-v1, #1145).
// Metadata RPCs are round trips to a replica: a fast cluster deserves a short
// timeout (fail over quickly), a slow one must not be declared dead at 5s.
const (
	// MetadataRPCTimeoutFloor is the shortest timeout any cluster gets.
	MetadataRPCTimeoutFloor = 500 * time.Millisecond
	// MetadataRPCTimeoutCeiling is the longest, regardless of measured RTT.
	MetadataRPCTimeoutCeiling = 10 * time.Second
	// MetadataRPCTimeoutFactor multiplies the observed mean RTT.
	MetadataRPCTimeoutFactor = 10
)

// adaptiveRPCTimeout derives a timeout from the cluster's measured mean RTT.
// It returns 0 when no RTT is known, so callers keep the configured default.
func adaptiveRPCTimeout(peers *PeerMap) time.Duration {
	if peers == nil {
		return 0
	}
	avgSeconds := peers.AvgPingLatencySeconds()
	if avgSeconds <= 0 {
		return 0
	}
	learned := time.Duration(avgSeconds * float64(time.Second) * MetadataRPCTimeoutFactor)
	return clampRPCTimeout(learned)
}

// clampRPCTimeout bounds a learned timeout to [floor, ceiling].
func clampRPCTimeout(d time.Duration) time.Duration {
	if d < MetadataRPCTimeoutFloor {
		return MetadataRPCTimeoutFloor
	}
	if d > MetadataRPCTimeoutCeiling {
		return MetadataRPCTimeoutCeiling
	}
	return d
}

// rpcTimeout returns the per-call timeout: an explicit override wins, then the
// RTT-derived value, then the published default.
func (m *MetadataRPCProvider) rpcTimeout() time.Duration {
	if m.RPCTimeout > 0 {
		return m.RPCTimeout
	}
	if m.transport != nil {
		if learned := adaptiveRPCTimeout(m.transport.Peers()); learned > 0 {
			return learned
		}
	}
	return MetadataRPCTimeout
}

// handleReplicateVersion applies a replicated version record locally and
// acknowledges. Apply is idempotent; a stale record never demotes a newer one.
func (m *MetadataRPCProvider) handleReplicateVersion(rpc *RPC) {
	args, err := DecodeReplicateVersionArgs(rpc.Payload)
	if err != nil {
		log.Printf("MetadataRPC: failed to decode ReplicateVersion from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}
	reply := &ReplicateVersionReply{RequestID: args.RequestID, Success: true}
	if args.VersioningStatus != "" {
		if serr := m.store.SetBucketVersioning(args.Bucket, args.VersioningStatus); serr != nil {
			reply.Success = false
			reply.Error = serr.Error()
		}
	}
	if reply.Success {
		if aerr := m.store.PutVersionRecord(args.Bucket, args.Key, args.Record); aerr != nil {
			reply.Success = false
			reply.Error = aerr.Error()
		}
	}
	payload, _ := EncodeReplicateVersionReply(reply)
	_ = m.transport.Send(rpc.From, &RPC{
		Type:    MsgReplicateVersionResponse,
		Payload: payload,
	})
}

// handleReplicateVersionResponse wakes the caller waiting on this request.
func (m *MetadataRPCProvider) handleReplicateVersionResponse(rpc *RPC) {
	reply, err := DecodeReplicateVersionReply(rpc.Payload)
	if err != nil {
		log.Printf("MetadataRPC: failed to decode ReplicateVersionResponse from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}
	m.versionPendingMu.Lock()
	ch, ok := m.versionPending[reply.RequestID]
	m.versionPendingMu.Unlock()
	if !ok {
		return
	}
	select {
	case ch <- reply:
	default:
	}
}

// ReplicateVersion sends one version record to a peer and waits for its
// acknowledgement, bounded by MetadataRPCTimeout.
func (m *MetadataRPCProvider) ReplicateVersion(peer int32, args *ReplicateVersionArgs) (*ReplicateVersionReply, error) {
	requestID := m.nextRequestID.Add(1)
	args.RequestID = requestID
	ch := make(chan *ReplicateVersionReply, 1)
	m.versionPendingMu.Lock()
	m.versionPending[requestID] = ch
	m.versionPendingMu.Unlock()
	defer func() {
		m.versionPendingMu.Lock()
		delete(m.versionPending, requestID)
		m.versionPendingMu.Unlock()
	}()

	payload, err := EncodeReplicateVersionArgs(args)
	if err != nil {
		return nil, fmt.Errorf("encode version replica: %w", err)
	}
	if serr := m.transport.Send(peer, &RPC{Type: MsgReplicateVersion, Payload: payload}); serr != nil {
		return nil, fmt.Errorf("send version replica to peer %d: %w", peer, serr)
	}
	select {
	case reply := <-ch:
		if !reply.Success {
			return reply, fmt.Errorf("peer %d rejected version record: %s: %w", peer, reply.Error, syscall.EIO)
		}
		return reply, nil
	case <-time.After(m.rpcTimeout()):
		return nil, fmt.Errorf("timeout replicating version to peer %d: %w", peer, syscall.ETIMEDOUT)
	}
}

// completePending wakes up a waiting caller with the response.
func (m *MetadataRPCProvider) completePending(from int32, reply interface{}, err error) {
	m.pendingMu.Lock()
	defer m.pendingMu.Unlock()
	// Find the pending request that expects a response from this peer
	for _, p := range m.pending {
		p.responses <- &MetadataResponse{From: from, Reply: reply, Error: err}
	}
}

// ReplicationFactor returns the ring's configured metadata replication factor.
func (r *Ring) ReplicationFactor() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.replicaM < 1 {
		return 1
	}
	return r.replicaM
}

// replicateToPeer sends one metadata replica and waits for its acknowledgement.
func (m *MetadataRPCProvider) replicateToPeer(peer int32, args *ReplicateMetadataArgs) (*ReplicateMetadataReply, error) {
	requestID := m.nextRequestID.Add(1)
	// Copy per call: the same args pointer is shared by concurrent replica
	// sends, so mutating it here would race with their encodes.
	call := *args
	call.RequestID = requestID
	ch := make(chan *ReplicateMetadataReply, 1)
	m.replicaPendingMu.Lock()
	m.replicaPending[requestID] = ch
	m.replicaPendingMu.Unlock()
	defer func() {
		m.replicaPendingMu.Lock()
		delete(m.replicaPending, requestID)
		m.replicaPendingMu.Unlock()
	}()

	payload, err := EncodeReplicateMetadataArgs(&call)
	if err != nil {
		return nil, fmt.Errorf("encode metadata replica: %w", err)
	}
	if serr := m.transport.Send(peer, &RPC{Type: MsgReplicateMetadata, Payload: payload}); serr != nil {
		return nil, fmt.Errorf("send metadata replica to peer %d: %w", peer, serr)
	}
	select {
	case reply := <-ch:
		if !reply.Success {
			return reply, fmt.Errorf("peer %d rejected metadata: %s: %w", peer, reply.Error, syscall.EIO)
		}
		return reply, nil
	case <-time.After(m.rpcTimeout()):
		return nil, fmt.Errorf("timeout replicating metadata to peer %d: %w", peer, syscall.ETIMEDOUT)
	}
}

// PutMetadata writes one object's metadata to its replica set and waits for a
// quorum (Phase 2, #1142). The caller's vector clock is advanced for this node
// before fan-out so replicas can order concurrent writes.
//
// Partial success is reported as an error: the caller decides whether to retry.
// Acks already received are not rolled back, because a later write carrying a
// newer vector clock supersedes them.
func (m *MetadataRPCProvider) PutMetadata(args *PutMetadataArgs) (*PutMetadataReply, error) {
	replicas, err := m.prepareWrite(args)
	if err != nil {
		return &PutMetadataReply{Success: false, Error: err.Error()}, err
	}
	need := m.writeQuorum(len(replicas))

	acks := 0
	if m.isLocalReplica(replicas) {
		if aerr := m.applyLocally(args); aerr != nil {
			log.Printf("AUDIT: local metadata apply failed for %q: %v", common.SanitizeLog(args.Name), common.SanitizeLog(aerr.Error()))
		} else {
			acks++
		}
	}
	remoteAcks, remoteErr := m.replicateAll(replicas, args)
	acks += remoteAcks

	if acks < need {
		if remoteErr != nil {
			log.Printf("AUDIT: metadata quorum short for %q: %v", args.Name, remoteErr)
		}
		return m.quorumFailureReply(args, acks, len(replicas), need), fmt.Errorf(
			"metadata quorum not reached (%d/%d, need %d): %w", acks, len(replicas), need, syscall.EIO)
	}
	m.maybeTriggerSplit()
	return &PutMetadataReply{Success: true, ExistingVClock: args.VectorClock}, nil
}

func (m *MetadataRPCProvider) maybeTriggerSplit() {
	m.readMu.RLock()
	threshold := m.splitPolicy.Threshold
	m.readMu.RUnlock()
	if threshold <= 0 || m.store == nil {
		return
	}
	objs, _, err := m.store.Stats()
	if err != nil {
		return
	}
	if _, triggered, serr := m.MaybeSplitShards(objs); serr != nil && !errors.Is(serr, syscall.EBUSY) {
		log.Printf("AUDIT: metadata shard split trigger failed: %v", serr)
	} else if triggered {
		log.Printf("AUDIT: metadata shard split started at %d objects", objs)
	}
	if completed, cerr := m.AutoCompleteSplit(); cerr != nil {
		log.Printf("AUDIT: metadata shard split auto-complete failed: %v", cerr)
	} else if completed {
		log.Printf("AUDIT: metadata shard split auto-completed after verification")
	}
}

// prepareWrite validates the arguments, resolves the shard key and replica set,
// and advances this node's vector-clock entry.
func (m *MetadataRPCProvider) prepareWrite(args *PutMetadataArgs) ([]int32, error) {
	if args == nil {
		return nil, fmt.Errorf("nil PutMetadataArgs: %w", syscall.EINVAL)
	}
	if args.ShardKey == "" {
		args.ShardKey = ShardKey(args.Name)
	}
	replicas := args.MetadataReplicas
	if len(replicas) == 0 {
		replicas = m.replicasForKey(args.ShardKey)
		args.MetadataReplicas = replicas
	}
	if len(replicas) == 0 {
		return nil, fmt.Errorf("no replicas for shard %q: %w", args.ShardKey, syscall.ENOTSUP)
	}
	// The write is causally after everything this node has seen.
	if int(m.localID) >= len(args.VectorClock) {
		grown := make([]uint64, m.localID+1)
		copy(grown, args.VectorClock)
		args.VectorClock = grown
	}
	args.VectorClock[m.localID]++
	return replicas, nil
}

// isLocalReplica reports whether this node belongs to the replica set.
func (m *MetadataRPCProvider) isLocalReplica(replicas []int32) bool {
	for _, id := range replicas {
		if id == m.localID {
			return true
		}
	}
	return false
}

// replicateAll sends the record to every remote replica concurrently and
// returns the acknowledgements collected, plus the first failure.
func (m *MetadataRPCProvider) replicateAll(replicas []int32, args *PutMetadataArgs) (int, error) {
	remote := make([]int32, 0, len(replicas))
	for _, id := range replicas {
		if id != m.localID {
			remote = append(remote, id)
		}
	}
	replicaArgs := &ReplicateMetadataArgs{
		ShardKey: args.ShardKey,
		Meta: map[string]interface{}{
			"Name":             args.Name,
			"Hash":             args.Hash,
			"Size":             args.Size,
			"RemotePath":       args.RemotePath,
			"VectorClock":      args.VectorClock,
			"ShardKey":         args.ShardKey,
			"MetadataReplicas": args.MetadataReplicas,
		},
	}
	encodedArgs, encErr := EncodeReplicateMetadataArgs(replicaArgs)
	if encErr != nil {
		return 0, fmt.Errorf("encode replicate args: %w", encErr)
	}

	type sendResult struct {
		peer int32
		err  error
	}
	acks := 0
	var firstErr error
	results := make(chan sendResult, len(remote))
	for _, peer := range remote {
		go func(p int32) { results <- sendResult{peer: p, err: m.replicateSafely(p, replicaArgs)} }(peer)
	}
	for i := 0; i < len(remote); i++ {
		res := <-results
		if res.err != nil {
			if firstErr == nil {
				firstErr = res.err
			}
			m.storeMetadataHint(res.peer, args.Name, metadataHintKindReplicate, encodedArgs)
			continue
		}
		acks++
	}
	return acks, firstErr
}

// replicateSafely wraps one replica send with recovery (Rule 37): a panic in a
// transport implementation becomes an EIO error for this replica instead of
// crashing the node mid-quorum.
func (m *MetadataRPCProvider) replicateSafely(peer int32, args *ReplicateMetadataArgs) (err error) {
	defer common.RecoverErrWith("MetadataRPC.replicateToPeer", syscall.EIO, &err)
	_, err = m.replicateToPeer(peer, args)
	return err
}

// quorumFailureReply builds the failure reply for a write that did not reach W.
func (m *MetadataRPCProvider) quorumFailureReply(args *PutMetadataArgs, acks, replicas, need int) *PutMetadataReply {
	return &PutMetadataReply{
		Success:        false,
		Error:          fmt.Sprintf("metadata quorum not reached: %d/%d acks, need %d", acks, replicas, need),
		ExistingVClock: args.VectorClock,
	}
}

// applyLocally writes the metadata to this node's store (used when the local
// node is a member of the replica set).
func (m *MetadataRPCProvider) applyLocally(args *PutMetadataArgs) error {
	if err := m.store.PutWithMetadata(
		args.Name,
		args.Hash,
		args.Size,
		args.RemotePath,
		nil,
		storage.MetadataFields{
			VectorClock:      args.VectorClock,
			ShardKey:         args.ShardKey,
			MetadataReplicas: args.MetadataReplicas,
		},
	); err != nil {
		return fmt.Errorf("apply metadata locally: %w", err)
	}
	return nil
}

// resolveToPeer asks one replica for its record.
func (m *MetadataRPCProvider) resolveToPeer(peer int32, args *ResolveMetadataArgs) (*ResolveMetadataReply, error) {
	requestID := m.nextRequestID.Add(1)
	call := *args
	call.RequestID = requestID
	ch := make(chan *ResolveMetadataReply, 1)
	m.resolvePendingMu.Lock()
	m.resolvePending[requestID] = ch
	m.resolvePendingMu.Unlock()
	defer func() {
		m.resolvePendingMu.Lock()
		delete(m.resolvePending, requestID)
		m.resolvePendingMu.Unlock()
	}()

	payload, err := EncodeResolveMetadataArgs(&call)
	if err != nil {
		return nil, fmt.Errorf("encode resolve: %w", err)
	}
	if serr := m.transport.Send(peer, &RPC{Type: MsgResolveMetadata, Payload: payload}); serr != nil {
		return nil, fmt.Errorf("send resolve to peer %d: %w", peer, serr)
	}
	select {
	case reply := <-ch:
		return reply, nil
	case <-time.After(m.rpcTimeout()):
		return nil, fmt.Errorf("timeout resolving metadata on peer %d: %w", peer, syscall.ETIMEDOUT)
	}
}

// resolveSafely wraps one replica read with recovery (Rule 37).
func (m *MetadataRPCProvider) resolveSafely(peer int32, args *ResolveMetadataArgs) (reply *ResolveMetadataReply, err error) {
	defer common.RecoverErrWith("MetadataRPC.resolveToPeer", syscall.EIO, &err)
	return m.resolveToPeer(peer, args)
}

// ResolveMetadata reads one object's metadata from the shard's replica set,
// orders conflicting records by vector clock and repairs stale replicas
// (R6 v2 Phase 3, #1142).
//
// Any replica may answer. Because a write needs a majority, the freshest record
// is present on at least one reachable replica; the reader picks the dominating
// vector clock, and for genuinely concurrent writes (neither dominates) it
// breaks the tie deterministically (newest modtime, then hash) and logs the
// conflict.
func (m *MetadataRPCProvider) ResolveMetadata(args *ResolveMetadataArgs) (*ResolveMetadataReply, error) {
	if args == nil || args.Name == "" {
		return &ResolveMetadataReply{Error: "missing name"}, fmt.Errorf("metadata resolve: empty name: %w", syscall.EINVAL)
	}
	shardKey := args.ShardKey
	if shardKey == "" {
		shardKey = ShardKey(args.Name)
	}
	replicas := m.replicasForKey(shardKey)
	if len(replicas) == 0 {
		return &ResolveMetadataReply{Error: "no replicas"}, fmt.Errorf("metadata resolve: no replicas for shard %q: %w", shardKey, syscall.ENOTSUP)
	}

	found, responded := m.collectReplicaRecords(replicas, args.Name)
	if err := m.checkReadQuorum(len(replicas), responded); err != nil {
		return &ResolveMetadataReply{Error: "read quorum not met"}, err
	}
	if len(found) == 0 {
		return &ResolveMetadataReply{Error: "not found", VectorClock: nil}, fmt.Errorf("metadata resolve: %q not found on any replica: %w", args.Name, syscall.ENOENT)
	}

	winner := pickWinner(found)
	if winner.conflict {
		log.Printf("AUDIT: metadata conflict for %q: concurrent vector clocks resolved deterministically (hash=%s)", args.Name, winner.reply.Hash)
	}
	m.repairReplicas(replicas, args.Name, found, winner.reply)
	m.applyResolvedLocally(replicas, args.Name, winner.reply, shardKey)
	return winner.reply, nil
}

// replicaRecord is one replica's answer, with the fields needed for ordering.
type replicaRecord struct {
	peer  int32
	reply *ResolveMetadataReply
}

// winnerRecord is the chosen record plus whether it was a concurrent conflict.
type winnerRecord struct {
	reply    *ResolveMetadataReply
	conflict bool
}

// collectReplicaRecords reads from the local replica (when this node is one) and
// every remote replica concurrently, keeping only records that exist.
func (m *MetadataRPCProvider) checkReadQuorum(replicas, responded int) error {
	m.readMu.RLock()
	mode := m.readConsistency
	m.readMu.RUnlock()
	if mode == "" || mode == "any" {
		return nil
	}
	need := replicas
	if mode == "quorum" {
		need = majorityQuorum(replicas)
	}
	if responded < need {
		return fmt.Errorf("metadata read quorum not met (%d/%d, need %d): %w", responded, replicas, need, syscall.EIO)
	}
	return nil
}

func (m *MetadataRPCProvider) collectReplicaRecords(replicas []int32, name string) ([]replicaRecord, int) {
	var found []replicaRecord
	responded := 0
	if m.isLocalReplica(replicas) {
		responded++
		if dm, err := m.store.GetDistributedMeta(name); err == nil {
			found = append(found, replicaRecord{peer: m.localID, reply: &ResolveMetadataReply{
				Hash: dm.Hash, Size: dm.Size, RemotePath: dm.RemotePath,
				VectorClock: dm.VectorClock, ShardKey: dm.ShardKey,
				MetadataReplicas: dm.MetadataReplicas, ModTime: dm.ModTime,
			}})
		}
	}

	remoteFound, remoteResponded := m.collectRemoteRecords(replicas, name)
	return append(found, remoteFound...), responded + remoteResponded
}

// collectRemoteRecords queries remote replicas concurrently and counts
// responses (including explicit not-found replies) for read-quorum checks.
func (m *MetadataRPCProvider) collectRemoteRecords(replicas []int32, name string) ([]replicaRecord, int) {
	remote := make([]int32, 0, len(replicas))
	for _, id := range replicas {
		if id != m.localID {
			remote = append(remote, id)
		}
	}
	type answer struct {
		peer      int32
		reply     *ResolveMetadataReply
		responded bool
	}
	answers := make(chan answer, len(remote))
	args := &ResolveMetadataArgs{Name: name}
	for _, peer := range remote {
		go func(p int32) {
			reply, err := m.resolveSafely(p, args)
			if err != nil || reply == nil {
				answers <- answer{peer: p}
				return
			}
			answers <- answer{peer: p, reply: reply, responded: true}
		}(peer)
	}
	var found []replicaRecord
	responded := 0
	for i := 0; i < len(remote); i++ {
		a := <-answers
		if a.responded {
			responded++
		}
		if a.reply != nil && a.reply.Hash != "" {
			found = append(found, replicaRecord{peer: a.peer, reply: a.reply})
		}
	}
	return found, responded
}

// pickWinner chooses the dominating record, breaking concurrent ties
// deterministically.
func pickWinner(records []replicaRecord) winnerRecord {
	winner := records[0]
	conflict := false
	for _, rec := range records[1:] {
		cmp := compareVectorClocks(rec.reply.VectorClock, winner.reply.VectorClock)
		switch {
		case cmp > 0:
			winner = rec
		case cmp == 0:
			// Concurrent (or identical): keep the deterministic tie-break.
			if tieBreakBeats(rec.reply, winner.reply) {
				winner = rec
				conflict = true
			} else if !sameRecord(rec.reply, winner.reply) {
				conflict = true
			}
		}
	}
	return winnerRecord{reply: winner.reply, conflict: conflict}
}

// compareVectorClocks returns 1 when a dominates b, -1 when b dominates a, and
// 0 when they are concurrent or equal.
func compareVectorClocks(a, b []uint64) int {
	aLess, aGreater := false, false
	n := len(a)
	if len(b) > n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		var av, bv uint64
		if i < len(a) {
			av = a[i]
		}
		if i < len(b) {
			bv = b[i]
		}
		if av < bv {
			aLess = true
		}
		if av > bv {
			aGreater = true
		}
	}
	switch {
	case aGreater && !aLess:
		return 1
	case aLess && !aGreater:
		return -1
	default:
		return 0
	}
}

// tieBreakBeats reports whether a should win over b when their clocks are
// concurrent: newest modification time, then lexicographically greater hash.
func tieBreakBeats(a, b *ResolveMetadataReply) bool {
	if a.ModTime != b.ModTime {
		return a.ModTime > b.ModTime
	}
	return a.Hash > b.Hash
}

// sameRecord reports whether two replies carry the same record.
func sameRecord(a, b *ResolveMetadataReply) bool {
	return a.Hash == b.Hash && a.Size == b.Size && a.RemotePath == b.RemotePath
}

// repairReplicas pushes the winner to replicas whose record differs, and to
// replicas that did not answer at all is out of scope (they re-learn on the next
// write or read-repair). Best-effort by design.
func (m *MetadataRPCProvider) repairReplicas(replicas []int32, name string, records []replicaRecord, winner *ResolveMetadataReply) {
	have := make(map[int32]*ResolveMetadataReply, len(records))
	for _, rec := range records {
		have[rec.peer] = rec.reply
	}
	meta := map[string]interface{}{
		"Name":        "",
		"Hash":        winner.Hash,
		"Size":        winner.Size,
		"RemotePath":  winner.RemotePath,
		"VectorClock": winner.VectorClock,
		"ShardKey":    winner.ShardKey,
	}
	_ = meta
	for _, peer := range replicas {
		if peer == m.localID {
			continue
		}
		rec := have[peer]
		if rec != nil && sameRecord(rec, winner) && compareVectorClocks(rec.VectorClock, winner.VectorClock) == 0 {
			continue
		}
		if err := m.replicateSafely(peer, &ReplicateMetadataArgs{ShardKey: winner.ShardKey, Meta: map[string]interface{}{
			"Name":             name,
			"Hash":             winner.Hash,
			"Size":             winner.Size,
			"RemotePath":       winner.RemotePath,
			"VectorClock":      winner.VectorClock,
			"ShardKey":         winner.ShardKey,
			"MetadataReplicas": winner.MetadataReplicas,
		}}); err != nil {
			log.Printf("AUDIT: read repair to peer %d failed: %v", peer, err)
		}
	}
}

// applyResolvedLocally caches the winner when this node is a replica.
func (m *MetadataRPCProvider) applyResolvedLocally(replicas []int32, name string, winner *ResolveMetadataReply, shardKey string) {
	if !m.isLocalReplica(replicas) {
		return
	}
	if dm, err := m.store.GetDistributedMeta(name); err == nil &&
		dm.Hash == winner.Hash && compareVectorClocks(dm.VectorClock, winner.VectorClock) >= 0 {
		return
	}
	if err := m.store.PutWithMetadata(name, winner.Hash, winner.Size, winner.RemotePath, nil,
		storage.MetadataFields{VectorClock: winner.VectorClock, ShardKey: shardKey, MetadataReplicas: winner.MetadataReplicas}); err != nil {
		log.Printf("AUDIT: failed to cache resolved metadata for %q: %v", common.SanitizeLog(name), common.SanitizeLog(err.Error()))
	}
}
