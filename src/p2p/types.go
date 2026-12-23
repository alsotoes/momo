package p2p

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// PeerState represents the liveness state of a peer in the cluster.
type PeerState int32

// PeerState values.
const (
	PeerStateAlive   PeerState = 0
	PeerStateSuspect PeerState = 1
	PeerStateOffline PeerState = 2
)

// maxPayloadSize is the maximum allowed size for a single decoded payload (1 MiB).
// This prevents unbounded allocations from malformed or malicious peers.
const maxPayloadSize = 1 << 20

// Peer represents a remote node in the P2P network.
type Peer struct {
	ID       int32
	Addr     string
	state    atomic.Int32
	lastSeen atomic.Int64
	rtt      atomic.Int64             // EWMA round-trip time in nanoseconds (0 = unknown)
	load     atomic.Pointer[PeerLoad] // last load report, nil until received
	cache    atomic.Pointer[[]string] // last cache advertisement, nil until received
	caps     atomic.Uint32            // gossip capability bits advertised by the peer (#1618)
	conn     net.Conn
	mu       sync.Mutex
	writeMu  sync.Mutex
}

// NewPeer creates a new Peer with the given ID and address.
func NewPeer(id int32, addr string) *Peer {
	p := &Peer{
		ID:   id,
		Addr: addr,
	}
	p.state.Store(int32(PeerStateAlive))
	p.lastSeen.Store(time.Now().UnixNano())
	return p
}

// State returns the current peer state.
func (p *Peer) State() PeerState {
	return PeerState(p.state.Load())
}

// SetState atomically updates the peer state.
func (p *Peer) SetState(s PeerState) {
	p.state.Store(int32(s))
}

// Caps returns the gossip capability bits the peer advertised (#1618).
func (p *Peer) Caps() uint32 { return p.caps.Load() }

// SetCaps stores the advertised capability bits (monotonic OR).
func (p *Peer) SetCaps(caps uint32) {
	if caps == 0 {
		return
	}
	for {
		old := p.caps.Load()
		if old&caps == caps || p.caps.CompareAndSwap(old, old|caps) {
			return
		}
	}
}

// HasCap reports whether the peer advertised the capability bit.
func (p *Peer) HasCap(capBit uint32) bool { return p.caps.Load()&capBit != 0 }

// LastSeen returns the last heartbeat timestamp in UnixNano.
func (p *Peer) LastSeen() time.Time {
	return time.Unix(0, p.lastSeen.Load())
}

// Touch updates the last seen timestamp to now.
func (p *Peer) Touch() {
	p.lastSeen.Store(time.Now().UnixNano())
}

// SetRTT records the peer's EWMA round-trip time. A zero value clears it back
// to "unknown".
func (p *Peer) SetRTT(rtt time.Duration) {
	p.rtt.Store(int64(rtt))
}

// RTT returns the peer's last recorded EWMA round-trip time, or 0 if unknown.
func (p *Peer) RTT() time.Duration {
	return time.Duration(p.rtt.Load())
}

// SetConn sets the underlying network connection for this peer.
func (p *Peer) SetConn(c net.Conn) {
	p.mu.Lock()
	p.conn = c
	p.mu.Unlock()
}

// Conn returns the underlying network connection, if any.
func (p *Peer) Conn() net.Conn {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.conn
}

// MessageType identifies the kind of gossip message.
type MessageType uint8

// MessageType values carried in gossip message headers.
const (
	MsgHeartbeat                 MessageType = 1
	MsgMembership                MessageType = 2
	MsgSuspect                   MessageType = 3
	MsgQuery                     MessageType = 4
	MsgQueryResponse             MessageType = 5
	MsgLeaseRequest              MessageType = 6
	MsgLeaseGrant                MessageType = 7
	MsgLeaseRelease              MessageType = 8
	MsgPing                      MessageType = 9
	MsgAck                       MessageType = 10
	MsgIndirectPing              MessageType = 11
	MsgOPRFEvalRequest           MessageType = 12
	MsgOPRFEvalResponse          MessageType = 13
	MsgPutMetadata               MessageType = 14
	MsgPutMetadataResponse       MessageType = 15
	MsgResolveMetadata           MessageType = 16
	MsgResolveMetadataResponse   MessageType = 17
	MsgReplicateMetadata         MessageType = 18
	MsgReplicateMetadataResponse MessageType = 19
	// 20/21 were the shard-list RPC pair. Removed in #1327: cluster-wide listing
	// is scatter-gather's job (SetGlobalLister), and nothing ever sent these.
	// The numbers stay unused so the wire enum does not shift.
	// R10 follow-up (#1233): replicate a version record to a peer.
	MsgReplicateVersion         MessageType = 22
	MsgReplicateVersionResponse MessageType = 23
	// R11 step 1 (#1261): publish this node's load to its gossip peers.
	MsgLoad MessageType = 24
	// R6 v2 (#1142): propagate a metadata tombstone to the replica set.
	MsgDeleteMetadata         MessageType = 25
	MsgDeleteMetadataResponse MessageType = 26
	// R11 (#1260): ask a peer whether it physically holds a blob, for live
	// failure-domain replica detection. No payload bytes transfer.
	MsgHasBlob         MessageType = 27
	MsgHasBlobResponse MessageType = 28
	// #1466: bounded cooperative cache advertisement (max 8 hashes).
	MsgCache MessageType = 29
	// #1450: gossip self-drain state (1-byte 0/1).
	MsgDrain MessageType = 30
	// #1438: gossip placement fingerprint (bounded string).
	MsgPlacement MessageType = 31
	// #1618: gzip-compressed HeartbeatPayload for peers that advertise
	// GossipCapHeartbeatGzip.
	MsgHeartbeatGzip MessageType = 32
)

// Gossip capability bits carried as a trailer in HeartbeatPayload (#1618) and
// remembered per peer. Old decoders ignore trailing payload bytes, so the
// trailer is mixed-version safe.
const (
	GossipCapHeartbeatGzip uint32 = 1 << 0
)

// heartbeatCapsMagic marks the optional capability trailer appended to an
// encoded HeartbeatPayload.
var heartbeatCapsMagic = [4]byte{'M', 'C', 'P', '1'}

// HeartbeatCompressThreshold is the encoded payload size from which the sender
// tries to compress a heartbeat (#1618). Smaller heartbeats stay plain.
const HeartbeatCompressThreshold = 256

// RPC is a remote procedure call exchanged between peers.
// Wire format (binary, length-prefixed):
//
//	[4 bytes: total length] [1 byte: msg type] [4 bytes: from ID] [N bytes: payload]
type RPC struct {
	From    int32
	Type    MessageType
	Payload []byte
}

// Encode serializes an RPC into a binary frame.
// The returned slice is self-contained (no references to r.Payload).
// maxRPCPayloadSize is the largest payload that fits the 1 MiB RPC frame
// accepted by DecodeRPC (4-byte length + 1-byte type + 4-byte from + payload).
const maxRPCPayloadSize = maxPayloadSize - 5

func (r *RPC) Encode() []byte {
	if r == nil || len(r.Payload) > maxRPCPayloadSize {
		return nil
	}
	totalLen := 5 + len(r.Payload)
	buf := make([]byte, 4+totalLen)
	binary.BigEndian.PutUint32(buf[0:4], uint32(totalLen))
	buf[4] = byte(r.Type)
	binary.BigEndian.PutUint32(buf[5:9], uint32(r.From))
	copy(buf[9:], r.Payload)
	return buf
}

// DecodeRPC reads a single RPC frame from the reader.
// It expects the 4-byte length prefix followed by the message body.
func DecodeRPC(r io.Reader) (*RPC, error) {
	var lenBuf [4]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return nil, fmt.Errorf("failed to read RPC length: %v: %w", err, syscall.EIO)
	}
	totalLen := binary.BigEndian.Uint32(lenBuf[:])
	if totalLen < 5 || totalLen > 1<<20 {
		return nil, fmt.Errorf("invalid RPC length %d: %w", totalLen, syscall.EBADMSG)
	}
	body := make([]byte, totalLen)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, fmt.Errorf("failed to read RPC body: %v: %w", err, syscall.EIO)
	}
	return &RPC{
		Type:    MessageType(body[0]),
		From:    int32(binary.BigEndian.Uint32(body[1:5])),
		Payload: body[5:],
	}, nil
}

// HeartbeatPayload is the payload of a MsgHeartbeat RPC.
// It contains the sender's known peer list for membership dissemination.
// Wire format (binary):
//
//	[4 bytes: peer count] [for each peer: 4 bytes ID + 2 bytes addr len + addr bytes]
type HeartbeatPayload struct {
	Peers []PeerInfo
	// Caps advertises the sender's gossip capability bits; encoded as an
	// optional trailer that older decoders ignore (#1618).
	Caps uint32
}

// heartbeatTrailerLen is the optional capability trailer size: magic + caps.
const heartbeatTrailerLen = 8

// PeerInfo is a compact peer representation for gossip payloads.
type PeerInfo struct {
	ID   int32
	Addr string
}

// Encode serializes a HeartbeatPayload into binary.
func (h *HeartbeatPayload) Encode() []byte {
	count := len(h.Peers)
	size := 4
	for _, p := range h.Peers {
		size += 4 + 2 + len(p.Addr)
	}
	if h.Caps != 0 {
		size += heartbeatTrailerLen
	}
	buf := make([]byte, size)
	binary.BigEndian.PutUint32(buf[0:4], uint32(count))
	off := 4
	for _, p := range h.Peers {
		binary.BigEndian.PutUint32(buf[off:off+4], uint32(p.ID))
		off += 4
		addrLen := len(p.Addr)
		binary.BigEndian.PutUint16(buf[off:off+2], uint16(addrLen))
		off += 2
		copy(buf[off:], p.Addr)
		off += addrLen
	}
	if h.Caps != 0 {
		copy(buf[off:off+4], heartbeatCapsMagic[:])
		binary.BigEndian.PutUint32(buf[off+4:off+8], h.Caps)
	}
	return buf
}

// decodeHeartbeatCapsTrailer reads the optional capability trailer left after
// the peer entries; absent or malformed trailers yield 0 caps and are ignored.
func decodeHeartbeatCapsTrailer(data []byte, off int) uint32 {
	if len(data)-off != heartbeatTrailerLen {
		return 0
	}
	if !bytes.Equal(data[off:off+4], heartbeatCapsMagic[:]) {
		return 0
	}
	return binary.BigEndian.Uint32(data[off+4 : off+8])
}

// DecodeHeartbeatPayload deserializes a HeartbeatPayload from binary.
func DecodeHeartbeatPayload(data []byte) (result *HeartbeatPayload, err error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Recovered from panic in DecodeHeartbeatPayload: %v", r)
			err = fmt.Errorf("panic in DecodeHeartbeatPayload: %v: %w", r, syscall.EIO)
		}
	}()

	if len(data) > maxPayloadSize {
		return nil, fmt.Errorf("heartbeat payload exceeds maxPayloadSize: %w", syscall.EBADMSG)
	}
	if len(data) < 4 {
		return nil, fmt.Errorf("heartbeat payload too short: %w", syscall.EBADMSG)
	}
	count := int(binary.BigEndian.Uint32(data[0:4]))
	off := 4
	maxCount := (len(data) - 4) / 6
	if count > maxCount {
		return nil, fmt.Errorf("heartbeat count %d exceeds data capacity %d: %w", count, maxCount, syscall.EINVAL)
	}
	peers := make([]PeerInfo, 0, count)
	for i := 0; i < count; i++ {
		if off+6 > len(data) {
			return nil, fmt.Errorf("truncated peer entry %d: %w", i, syscall.EBADMSG)
		}
		id := int32(binary.BigEndian.Uint32(data[off : off+4]))
		off += 4
		addrLen := int(binary.BigEndian.Uint16(data[off : off+2]))
		off += 2
		if off+addrLen > len(data) {
			return nil, fmt.Errorf("truncated peer addr %d: %w", i, syscall.EBADMSG)
		}
		addr := string(data[off : off+addrLen])
		off += addrLen
		peers = append(peers, PeerInfo{ID: id, Addr: addr})
	}
	return &HeartbeatPayload{Peers: peers, Caps: decodeHeartbeatCapsTrailer(data, off)}, nil
}

// CompressHeartbeatPayload gzips an encoded heartbeat payload at BestSpeed
// (#1618). The caller only uses the result when it is smaller than the input.
func CompressHeartbeatPayload(plain []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil, fmt.Errorf("gzip init: %v: %w", err, syscall.EIO)
	}
	if _, err := zw.Write(plain); err != nil {
		return nil, fmt.Errorf("gzip write: %v: %w", err, syscall.EIO)
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("gzip close: %v: %w", err, syscall.EIO)
	}
	return buf.Bytes(), nil
}

// DecompressHeartbeatPayload inflates a compressed heartbeat payload with a
// hard output cap of maxPayloadSize (zip-bomb defense, #1618). Malformed or
// oversized output is rejected with EBADMSG.
func DecompressHeartbeatPayload(data []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("malformed compressed heartbeat: %v: %w", err, syscall.EBADMSG)
	}
	defer func() { _ = zr.Close() }()
	out, err := io.ReadAll(io.LimitReader(zr, maxPayloadSize+1))
	if err != nil {
		return nil, fmt.Errorf("failed to decompress heartbeat: %v: %w", err, syscall.EBADMSG)
	}
	if len(out) > maxPayloadSize {
		return nil, fmt.Errorf("decompressed heartbeat exceeds %d bytes: %w", maxPayloadSize, syscall.EBADMSG)
	}
	return out, nil
}

// QueryType identifies the kind of scatter-gather query.
type QueryType uint8

// QueryType values.
const (
	QueryList   QueryType = 1
	QueryGet    QueryType = 2
	QueryHas    QueryType = 3
	QueryDelete QueryType = 4
)

// QueryPayload is the payload of a MsgQuery RPC.
// Wire format: [1 byte: query type] [8 bytes: request ID] [N bytes: data]
type QueryPayload struct {
	Type      QueryType
	RequestID uint64
	Data      []byte
}

// Encode serializes a QueryPayload into binary.
func (q *QueryPayload) Encode() []byte {
	buf := make([]byte, 1+8+len(q.Data))
	buf[0] = byte(q.Type)
	binary.BigEndian.PutUint64(buf[1:9], q.RequestID)
	copy(buf[9:], q.Data)
	return buf
}

// DecodeQueryPayload deserializes a QueryPayload from binary.
func DecodeQueryPayload(data []byte) (*QueryPayload, error) {
	if len(data) > maxPayloadSize {
		return nil, fmt.Errorf("query payload too large: %d (errno=%d)", len(data), syscall.EFBIG)
	}
	if len(data) < 9 {
		return nil, fmt.Errorf("query payload too short: %w", syscall.EBADMSG)
	}
	return &QueryPayload{
		Type:      QueryType(data[0]),
		RequestID: binary.BigEndian.Uint64(data[1:9]),
		Data:      data[9:],
	}, nil
}

// QueryResponsePayload is the payload of a MsgQueryResponse RPC.
// Wire format: [8 bytes: request ID] [4 bytes: data len] [N bytes: data] [2 bytes: err len] [M bytes: err]
type QueryResponsePayload struct {
	RequestID uint64
	Data      []byte
	Error     string
}

// Encode serializes a QueryResponsePayload into binary.
func (q *QueryResponsePayload) Encode() []byte {
	errLen := len(q.Error)
	buf := make([]byte, 8+4+len(q.Data)+2+errLen)
	binary.BigEndian.PutUint64(buf[0:8], q.RequestID)
	binary.BigEndian.PutUint32(buf[8:12], uint32(len(q.Data)))
	copy(buf[12:], q.Data)
	off := 12 + len(q.Data)
	binary.BigEndian.PutUint16(buf[off:off+2], uint16(errLen))
	off += 2
	copy(buf[off:], q.Error)
	return buf
}

// DecodeQueryResponsePayload deserializes a QueryResponsePayload from binary.
func DecodeQueryResponsePayload(data []byte) (*QueryResponsePayload, error) {
	if len(data) > maxPayloadSize {
		return nil, fmt.Errorf("query response payload too large: %d (errno=%d)", len(data), syscall.EFBIG)
	}
	if len(data) < 14 {
		return nil, fmt.Errorf("query response payload too short: %w", syscall.EBADMSG)
	}
	reqID := binary.BigEndian.Uint64(data[0:8])
	dataLen := int(binary.BigEndian.Uint32(data[8:12]))
	if 12+dataLen+2 > len(data) {
		return nil, fmt.Errorf("truncated query response data: %w", syscall.EBADMSG)
	}
	respData := make([]byte, dataLen)
	copy(respData, data[12:12+dataLen])
	off := 12 + dataLen
	errLen := int(binary.BigEndian.Uint16(data[off : off+2]))
	off += 2
	if off+errLen > len(data) {
		return nil, fmt.Errorf("truncated query response error: %w", syscall.EBADMSG)
	}
	return &QueryResponsePayload{
		RequestID: reqID,
		Data:      respData,
		Error:     string(data[off : off+errLen]),
	}, nil
}

// LeasePayload is the payload for lease request/grant/release RPCs.
// Wire format: [8 bytes: lease ID] [4 bytes: key len] [N bytes: key] [8 bytes: expiry unixnano]
type LeasePayload struct {
	LeaseID uint64
	Key     string
	Expiry  int64
}

// Encode serializes a LeasePayload into binary.
func (l *LeasePayload) Encode() []byte {
	keyLen := len(l.Key)
	buf := make([]byte, 8+4+keyLen+8)
	binary.BigEndian.PutUint64(buf[0:8], l.LeaseID)
	binary.BigEndian.PutUint32(buf[8:12], uint32(keyLen))
	copy(buf[12:], l.Key)
	off := 12 + keyLen
	binary.BigEndian.PutUint64(buf[off:off+8], uint64(l.Expiry))
	return buf
}

// DecodeLeasePayload deserializes a LeasePayload from binary.
func DecodeLeasePayload(data []byte) (*LeasePayload, error) {
	if len(data) > maxPayloadSize {
		return nil, fmt.Errorf("lease payload too large: %d (errno=%d)", len(data), syscall.EFBIG)
	}
	if len(data) < 20 {
		return nil, fmt.Errorf("lease payload too short: %w", syscall.EBADMSG)
	}
	leaseID := binary.BigEndian.Uint64(data[0:8])
	keyLen := int(binary.BigEndian.Uint32(data[8:12]))
	if 12+keyLen+8 > len(data) {
		return nil, fmt.Errorf("truncated lease payload key: %w", syscall.EBADMSG)
	}
	key := string(data[12 : 12+keyLen])
	off := 12 + keyLen
	expiry := int64(binary.BigEndian.Uint64(data[off : off+8]))
	return &LeasePayload{
		LeaseID: leaseID,
		Key:     key,
		Expiry:  expiry,
	}, nil
}

// ModeDigest is one bounded per-mode performance summary exchanged over SWIM
// gossip load reports (#1475).
type ModeDigest struct {
	Mode        int
	LatencyNs   int64
	Throughput  float64
	SuccessRate float64
	ErrorRate   float64
	Samples     int
}

// PeerLoad is the bounded load summary a node publishes to its gossip peers
// (R11 step 1, #1261). It exists so a future redirect rule can compare nodes
// using only the local gossip view — no coordinator, no query fan-out.
type PeerLoad struct {
	// DiskUsedPercent is the local data-disk utilisation, 0-100.
	DiskUsedPercent uint8
	// InflightRequests is the number of requests currently being served.
	InflightRequests uint32
	// ReplicationQueue is the number of blobs awaiting replication.
	ReplicationQueue uint32
	// UpdatedUnixNano is when the reporting node sampled the values.
	UpdatedUnixNano int64
	// ModeDigestCount is the number of valid entries in ModeDigest (<= 8).
	ModeDigestCount uint8
	// ModeDigest is a bounded per-mode performance digest (max 8 entries).
	ModeDigest [maxModeDigestEntries]ModeDigest
}

// LoadPayload is the wire form of MsgLoad.
// Wire format: [1B disk%] [3B reserved] [4B inflight] [4B queue] [8B updated]
// optionally followed by [1B count] [count * 37B mode digest entries].
const (
	loadPayloadSize      = 20
	maxModeDigestEntries = 8
	modeDigestEntrySize  = 37
	modeDigestHeaderSize = 1
)

// Encode serializes a LoadPayload into its base 20-byte wire form, appending a
// bounded mode digest section when present.
func (l *PeerLoad) Encode() []byte {
	count := int(l.ModeDigestCount)
	if count > maxModeDigestEntries {
		count = maxModeDigestEntries
	}
	size := loadPayloadSize
	if count > 0 {
		size += modeDigestHeaderSize + count*modeDigestEntrySize
	}
	buf := make([]byte, size)
	buf[0] = l.DiskUsedPercent
	binary.BigEndian.PutUint32(buf[4:8], l.InflightRequests)
	binary.BigEndian.PutUint32(buf[8:12], l.ReplicationQueue)
	binary.BigEndian.PutUint64(buf[12:20], uint64(l.UpdatedUnixNano))
	if count == 0 {
		return buf
	}
	buf[loadPayloadSize] = byte(count)
	off := loadPayloadSize + modeDigestHeaderSize
	for i := 0; i < count; i++ {
		e := l.ModeDigest[i]
		buf[off] = byte(e.Mode)
		binary.BigEndian.PutUint64(buf[off+1:off+9], uint64(e.LatencyNs))
		binary.BigEndian.PutUint64(buf[off+9:off+17], math.Float64bits(e.Throughput))
		binary.BigEndian.PutUint64(buf[off+17:off+25], math.Float64bits(e.SuccessRate))
		binary.BigEndian.PutUint64(buf[off+25:off+33], math.Float64bits(e.ErrorRate))
		binary.BigEndian.PutUint32(buf[off+33:off+37], uint32(e.Samples))
		off += modeDigestEntrySize
	}
	return buf
}

// DecodeLoadPayload parses a MsgLoad payload, rejecting oversized, short, or
// out-of-range values (a peer must not be able to claim 300% disk).
func DecodeLoadPayload(data []byte) (*PeerLoad, error) {
	if len(data) > maxPayloadSize {
		return nil, fmt.Errorf("load payload too large: %d (errno=%d)", len(data), syscall.EFBIG)
	}
	if len(data) < loadPayloadSize {
		return nil, fmt.Errorf("load payload too short: %w", syscall.EBADMSG)
	}
	if data[0] > 100 {
		return nil, fmt.Errorf("load payload disk percent out of range: %d: %w", data[0], syscall.EBADMSG)
	}
	load := &PeerLoad{
		DiskUsedPercent:  data[0],
		InflightRequests: binary.BigEndian.Uint32(data[4:8]),
		ReplicationQueue: binary.BigEndian.Uint32(data[8:12]),
		UpdatedUnixNano:  int64(binary.BigEndian.Uint64(data[12:20])),
	}
	if len(data) == loadPayloadSize {
		return load, nil
	}
	count := int(data[loadPayloadSize])
	if count > maxModeDigestEntries {
		return nil, fmt.Errorf("load payload digest count out of range: %d: %w", count, syscall.EBADMSG)
	}
	want := loadPayloadSize + modeDigestHeaderSize + count*modeDigestEntrySize
	if len(data) != want {
		return nil, fmt.Errorf("load payload digest length mismatch: %d != %d: %w", len(data), want, syscall.EBADMSG)
	}
	off := loadPayloadSize + modeDigestHeaderSize
	load.ModeDigestCount = uint8(count)
	for i := 0; i < count; i++ {
		load.ModeDigest[i] = ModeDigest{
			Mode:        int(data[off]),
			LatencyNs:   int64(binary.BigEndian.Uint64(data[off+1 : off+9])),
			Throughput:  math.Float64frombits(binary.BigEndian.Uint64(data[off+9 : off+17])),
			SuccessRate: math.Float64frombits(binary.BigEndian.Uint64(data[off+17 : off+25])),
			ErrorRate:   math.Float64frombits(binary.BigEndian.Uint64(data[off+25 : off+33])),
			Samples:     int(binary.BigEndian.Uint32(data[off+33 : off+37])),
		}
		off += modeDigestEntrySize
	}
	return load, nil
}

// SetLoad stores the latest load report for the peer.
func (p *Peer) SetLoad(l PeerLoad) { p.load.Store(&l) }

// SetCache stores a bounded copy of the peer's advertised cached hashes.
func (p *Peer) SetCache(hashes []string) {
	cp := make([]string, len(hashes))
	copy(cp, hashes)
	p.cache.Store(&cp)
}

// CachedHashes returns the peer's last advertised cached hashes.
func (p *Peer) CachedHashes() []string {
	c := p.cache.Load()
	if c == nil {
		return nil
	}
	return *c
}

// CacheAdvertisementMaxHashes bounds a single cache advertisement (#1466).
const CacheAdvertisementMaxHashes = 8

// PlacementFingerprintMaxLen bounds the gossip placement fingerprint payload (#1438).
const PlacementFingerprintMaxLen = 128

// EncodePlacementFingerprint validates and encodes the placement fingerprint
// (legacy fingerprint-only payload, epoch 0).
func EncodePlacementFingerprint(fp string) ([]byte, error) {
	return EncodePlacementInfo(fp, 0)
}

// PlacementInfo carries fingerprint and configuration epoch (#1438/#1520).
type PlacementInfo struct {
	Fingerprint string
	Epoch       uint64
}

// EncodePlacementInfo validates and encodes fingerprint|epoch (bounded).
func EncodePlacementInfo(fp string, epoch uint64) ([]byte, error) {
	if fp == "" || len(fp) > PlacementFingerprintMaxLen {
		return nil, fmt.Errorf("invalid placement fingerprint length: %w", syscall.EINVAL)
	}
	payload := fmt.Sprintf("%s|%d", fp, epoch)
	if len(payload) > PlacementFingerprintMaxLen {
		return nil, fmt.Errorf("placement info too long: %w", syscall.EINVAL)
	}
	return []byte(payload), nil
}

// DecodePlacementFingerprint decodes legacy fingerprint-only or fingerprint|epoch.
func DecodePlacementFingerprint(data []byte) (string, error) {
	info, err := DecodePlacementInfo(data)
	if err != nil {
		return "", err
	}
	return info.Fingerprint, nil
}

// DecodePlacementInfo decodes the bounded placement payload; legacy payloads
// without '|' decode with epoch 0.
func DecodePlacementInfo(data []byte) (PlacementInfo, error) {
	if len(data) == 0 || len(data) > PlacementFingerprintMaxLen {
		return PlacementInfo{}, fmt.Errorf("invalid placement fingerprint payload: %w", syscall.EBADMSG)
	}
	s := string(data)
	idx := strings.LastIndexByte(s, '|')
	if idx < 0 {
		return PlacementInfo{Fingerprint: s}, nil
	}
	if idx == 0 || idx == len(s)-1 {
		return PlacementInfo{}, fmt.Errorf("invalid placement info format: %w", syscall.EBADMSG)
	}
	epoch, err := strconv.ParseUint(s[idx+1:], 10, 64)
	if err != nil {
		return PlacementInfo{}, fmt.Errorf("invalid placement epoch: %w", syscall.EBADMSG)
	}
	return PlacementInfo{Fingerprint: s[:idx], Epoch: epoch}, nil
}

// EncodeDrainState encodes the 1-byte gossip self-drain state (#1450).
func EncodeDrainState(draining bool) []byte {
	if draining {
		return []byte{1}
	}
	return []byte{0}
}

// DecodeDrainState validates the 1-byte gossip self-drain state (#1450).
func DecodeDrainState(data []byte) (bool, error) {
	if len(data) != 1 || (data[0] != 0 && data[0] != 1) {
		return false, fmt.Errorf("invalid drain state payload: %w", syscall.EBADMSG)
	}
	return data[0] == 1, nil
}

// EncodeCacheAdvertisement encodes up to 8 fixed-width 64-byte hash ids.
// Payload: [1 byte count][count * 64 bytes ASCII hash].
func EncodeCacheAdvertisement(hashes []string) []byte {
	if len(hashes) > CacheAdvertisementMaxHashes {
		hashes = hashes[:CacheAdvertisementMaxHashes]
	}
	out := make([]byte, 1+len(hashes)*64)
	out[0] = byte(len(hashes))
	for i, h := range hashes {
		copy(out[1+i*64:1+(i+1)*64], h)
	}
	return out
}

// DecodeCacheAdvertisement parses a bounded MsgCache payload, rejecting
// malformed counts, wrong lengths, non-hex/non-ASCII hash ids, or oversized input.
func DecodeCacheAdvertisement(data []byte) ([]string, error) {
	if len(data) < 1 {
		return nil, fmt.Errorf("cache advertisement too short: %w", syscall.EBADMSG)
	}
	count := int(data[0])
	if count > CacheAdvertisementMaxHashes || len(data) != 1+count*64 {
		return nil, fmt.Errorf("cache advertisement length mismatch: %w", syscall.EBADMSG)
	}
	out := make([]string, 0, count)
	for i := 0; i < count; i++ {
		raw := data[1+i*64 : 1+(i+1)*64]
		trimmed := bytes.TrimRight(raw, "\x00")
		if len(trimmed) == 0 || len(trimmed) > 64 {
			return nil, fmt.Errorf("cache advertisement invalid hash: %w", syscall.EBADMSG)
		}
		for _, b := range trimmed {
			if (b < '0' || b > '9') && (b < 'a' || b > 'f') {
				return nil, fmt.Errorf("cache advertisement non-hex hash: %w", syscall.EBADMSG)
			}
		}
		out = append(out, string(trimmed))
	}
	return out, nil
}

// Load returns the last load report a peer published, or false if none yet.
func (p *Peer) Load() (PeerLoad, bool) {
	l := p.load.Load()
	if l == nil {
		return PeerLoad{}, false
	}
	return *l, true
}

// PingPayload is the payload of MsgPing, MsgAck, and MsgIndirectPing RPCs.
// Wire format: [8 bytes: ping ID] [4 bytes: target ID] [8 bytes: timestamp unixnano]
type PingPayload struct {
	PingID    uint64
	TargetID  int32
	Timestamp int64
}

// Encode serializes a PingPayload into binary.
func (p *PingPayload) Encode() []byte {
	buf := make([]byte, 20)
	binary.BigEndian.PutUint64(buf[0:8], p.PingID)
	binary.BigEndian.PutUint32(buf[8:12], uint32(p.TargetID))
	binary.BigEndian.PutUint64(buf[12:20], uint64(p.Timestamp))
	return buf
}

// DecodePingPayload deserializes a PingPayload from binary.
func DecodePingPayload(data []byte) (*PingPayload, error) {
	if len(data) > maxPayloadSize {
		return nil, fmt.Errorf("ping payload too large: %d (errno=%d)", len(data), syscall.EFBIG)
	}
	if len(data) < 20 {
		return nil, fmt.Errorf("ping payload too short: %w", syscall.EBADMSG)
	}
	return &PingPayload{
		PingID:    binary.BigEndian.Uint64(data[0:8]),
		TargetID:  int32(binary.BigEndian.Uint32(data[8:12])),
		Timestamp: int64(binary.BigEndian.Uint64(data[12:20])),
	}, nil
}

// OPRFEvalRequestPayload is the payload of a MsgOPRFEvalRequest RPC.
// Wire format: [8 bytes: request ID] [1 byte: share index] [4 bytes: blinded len] [N bytes: blinded]
type OPRFEvalRequestPayload struct {
	RequestID  uint64
	ShareIndex byte
	Blinded    []byte
}

// Encode serializes an OPRFEvalRequestPayload into binary.
func (o *OPRFEvalRequestPayload) Encode() []byte {
	buf := make([]byte, 8+1+4+len(o.Blinded))
	binary.BigEndian.PutUint64(buf[0:8], o.RequestID)
	buf[8] = o.ShareIndex
	binary.BigEndian.PutUint32(buf[9:13], uint32(len(o.Blinded)))
	copy(buf[13:], o.Blinded)
	return buf
}

// DecodeOPRFEvalRequestPayload deserializes an OPRFEvalRequestPayload.
func DecodeOPRFEvalRequestPayload(data []byte) (*OPRFEvalRequestPayload, error) {
	if len(data) > maxPayloadSize {
		return nil, fmt.Errorf("oprf request payload too large: %d (errno=%d)", len(data), syscall.EFBIG)
	}
	if len(data) < 13 {
		return nil, fmt.Errorf("oprf request payload too short: %w", syscall.EBADMSG)
	}
	blindedLen := int(binary.BigEndian.Uint32(data[9:13]))
	if 13+blindedLen > len(data) {
		return nil, fmt.Errorf("truncated oprf request blinded data: %w", syscall.EBADMSG)
	}
	blinded := make([]byte, blindedLen)
	copy(blinded, data[13:13+blindedLen])
	return &OPRFEvalRequestPayload{
		RequestID:  binary.BigEndian.Uint64(data[0:8]),
		ShareIndex: data[8],
		Blinded:    blinded,
	}, nil
}

// OPRFEvalResponsePayload is the payload of a MsgOPRFEvalResponse RPC.
// Wire format: [8 bytes: request ID] [1 byte: share index] [2 bytes: err len] [M bytes: err] [4 bytes: eval len] [N bytes: eval]
type OPRFEvalResponsePayload struct {
	RequestID  uint64
	ShareIndex byte
	Error      string
	Eval       []byte
}

// Encode serializes an OPRFEvalResponsePayload into binary.
func (o *OPRFEvalResponsePayload) Encode() []byte {
	errLen := len(o.Error)
	buf := make([]byte, 8+1+2+errLen+4+len(o.Eval))
	binary.BigEndian.PutUint64(buf[0:8], o.RequestID)
	buf[8] = o.ShareIndex
	binary.BigEndian.PutUint16(buf[9:11], uint16(errLen))
	copy(buf[11:], o.Error)
	off := 11 + errLen
	binary.BigEndian.PutUint32(buf[off:off+4], uint32(len(o.Eval)))
	copy(buf[off+4:], o.Eval)
	return buf
}

// DecodeOPRFEvalResponsePayload deserializes an OPRFEvalResponsePayload.
func DecodeOPRFEvalResponsePayload(data []byte) (*OPRFEvalResponsePayload, error) {
	if len(data) > maxPayloadSize {
		return nil, fmt.Errorf("oprf response payload too large: %d (errno=%d)", len(data), syscall.EFBIG)
	}
	if len(data) < 11 {
		return nil, fmt.Errorf("oprf response payload too short: %w", syscall.EBADMSG)
	}
	reqID := binary.BigEndian.Uint64(data[0:8])
	shareIndex := data[8]
	errLen := int(binary.BigEndian.Uint16(data[9:11]))
	if 11+errLen+4 > len(data) {
		return nil, fmt.Errorf("truncated oprf response error: %w", syscall.EBADMSG)
	}
	errStr := string(data[11 : 11+errLen])
	off := 11 + errLen
	if off+4 > len(data) {
		return nil, fmt.Errorf("truncated oprf response eval: %w", syscall.EBADMSG)
	}
	evalLen := int(binary.BigEndian.Uint32(data[off : off+4]))
	if off+4+evalLen > len(data) {
		return nil, fmt.Errorf("truncated oprf response eval: %w", syscall.EBADMSG)
	}
	var eval []byte
	if evalLen > 0 {
		eval = make([]byte, evalLen)
		copy(eval, data[off+4:])
	}
	return &OPRFEvalResponsePayload{
		RequestID:  reqID,
		ShareIndex: shareIndex,
		Error:      errStr,
		Eval:       eval,
	}, nil
}
