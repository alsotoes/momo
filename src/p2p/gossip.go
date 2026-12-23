package p2p

import (
	"log"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
)

// MaxPeersInHeartbeat is the upper bound on peers processed from a single
// heartbeat or membership RPC to prevent CPU exhaustion via malicious packets.
const MaxPeersInHeartbeat = 256

// minGossipFanout is the lower bound on the adaptive gossip fanout. Even a tiny
// cluster should gossip to at least one peer.
const minGossipFanout = 1

// maxGossipFanout bounds the adaptive gossip fanout so a single node never
// floods a very large cluster with heartbeats (Rule 32).
const maxGossipFanout = 10

// GossipConfig holds configuration for the Gossiper.
type GossipConfig struct {
	LocalID           int32
	HeartbeatInterval time.Duration
	SuspicionTimeout  time.Duration
	Fanout            int
	PingTimeout       time.Duration
	IndirectPingCount int
	RTTAlpha          float64
	// Phi configures the optional phi-accrual failure detector (#1459).
	Phi PhiConfig
}

// DefaultGossipConfig returns sensible defaults for gossip.
func DefaultGossipConfig(localID int32) GossipConfig {
	return GossipConfig{
		LocalID:           localID,
		HeartbeatInterval: 1 * time.Second,
		SuspicionTimeout:  5 * time.Second,
		Fanout:            3,
		PingTimeout:       500 * time.Millisecond,
		IndirectPingCount: 3,
		RTTAlpha:          0.25,
	}
}

// effectiveFanout resolves the fanout to use for a heartbeat. An explicitly
// configured fanout > 0 is honored verbatim (backward compatible); a fanout
// of 0 (or negative) means adaptive, scaling with the current alive peer count
// (issue #825).
func effectiveFanout(cfgFanout, aliveCount int) int {
	if cfgFanout > 0 {
		return cfgFanout
	}
	return adaptiveFanout(aliveCount)
}

// adaptiveFanout returns ceil(ln(N)) clamped to [minGossipFanout, maxGossipFanout],
// so gossip fanout scales with cluster size while remaining bounded (Rule 32).
// N <= 0 yields minGossipFanout.
func adaptiveFanout(aliveCount int) int {
	if aliveCount <= 1 {
		return minGossipFanout
	}
	// ceil(ln(N)) via integer math: count multiplications of e until >= N.
	f := minGossipFanout
	n := float64(aliveCount)
	for v := 2.718281828459045; v < n; v *= 2.718281828459045 {
		f++
		if f >= maxGossipFanout {
			return maxGossipFanout
		}
	}
	return f
}

// rttTracker tracks round-trip times per peer using an exponentially
// weighted moving average (EWMA).
type rttTracker struct {
	mu    sync.Mutex
	rtts  map[int32]time.Duration
	alpha float64
}

func newRTTTracker(alpha float64) *rttTracker {
	return &rttTracker{
		rtts:  make(map[int32]time.Duration),
		alpha: alpha,
	}
}

// Update records a new RTT sample for the given peer and returns the updated EWMA.
func (r *rttTracker) Update(peerID int32, sample time.Duration) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	prev, ok := r.rtts[peerID]
	if !ok {
		r.rtts[peerID] = sample
		return sample
	}
	updated := time.Duration(float64(prev)*(1-r.alpha) + float64(sample)*r.alpha)
	r.rtts[peerID] = updated
	return updated
}

// Get returns the current EWMA RTT for the given peer, or 0 if unknown.
func (r *rttTracker) Get(peerID int32) time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rtts[peerID]
}

// pendingPing tracks a ping awaiting an ack.
type pendingPing struct {
	pingID   uint64
	targetID int32
	sentAt   time.Time
	ackCh    chan struct{}
}

// Gossiper runs the gossip protocol on top of a Transport.
// It periodically sends heartbeats to random peers, merges membership
// information from received heartbeats, and marks unreachable peers as suspect/offline.
type Gossiper struct {
	cfg       GossipConfig
	transport Transport
	done      chan struct{}
	closed    bool
	mu        sync.Mutex
	wg        sync.WaitGroup

	// Runtime tunables snapshot (#1449): readers load atomically; writers
	// serialize read-modify-write under tunablesMu and notify loops via
	// tunablesChanged.
	tunables        atomic.Pointer[GossipTunables]
	tunablesMu      sync.Mutex
	tunablesChanged chan struct{}

	cbMu    sync.RWMutex
	onJoin  func(peer *Peer)
	onLeave func(peerID int32)
	// stateObservers are notified when a peer degrades to SUSPECT or OFFLINE
	// (R11/coordinator failover: leases react in ~5 s instead of the TTL).
	stateObservers []func(peerID int32, state PeerState)
	scatterGather  *ScatterGather
	leaseManager   *LeaseManager
	oprfProvider   *OPRFProvider
	metadataRPC    *MetadataRPCProvider
	blobPresence   *BlobPresenceProvider

	// loadProvider samples local load for MsgLoad broadcasts (R11, #1261).
	// Nil disables publishing; receivers then keep no load view.
	loadProvider func() PeerLoad
	// cacheProvider advertises bounded cached hashes for MsgCache (#1466).
	cacheProvider func() []string
	// drainProvider publishes local self-drain state (#1450).
	drainProvider func() bool
	// drainObserver learns peers' self-drain state (#1450).
	drainObserver func(peerID int32, draining bool)

	// #1618 heartbeat compression counters.
	heartbeatsCompressed atomic.Uint64
	heartbeatsPlain      atomic.Uint64
	heartbeatsRejected   atomic.Uint64
	// placementProvider publishes local placement fingerprint (#1438).
	placementProvider func() PlacementInfo
	// placementObserver learns peers' placement fingerprint (#1438).
	placementObserver func(peerID int32, info PlacementInfo)

	// phi tracks optional phi-accrual failure detection (#1459). Nil in off mode.
	phi *phiTracker

	rtt          *rttTracker
	pendingMu    sync.Mutex
	pendingPings map[uint64]*pendingPing
	nextPingID   atomic.Uint64
}

// NewGossiper creates a new Gossiper.
func NewGossiper(cfg GossipConfig, transport Transport) *Gossiper {
	g := &Gossiper{
		cfg:             cfg,
		transport:       transport,
		done:            make(chan struct{}),
		rtt:             newRTTTracker(cfg.RTTAlpha),
		pendingPings:    make(map[uint64]*pendingPing),
		tunablesChanged: make(chan struct{}, 1),
	}
	initial := gossipTunablesFromConfig(cfg)
	g.tunables.Store(&initial)
	if cfg.Phi.Mode == PhiModeWarn || cfg.Phi.Mode == PhiModeEnforce {
		g.phi = newPhiTracker(cfg.Phi)
	}
	return g
}

// PhiStatus returns the bounded phi detector status; mode off when disabled.
func (g *Gossiper) PhiStatus() PhiStatus {
	if g.phi == nil {
		return PhiStatus{Mode: PhiModeOff}
	}
	return g.phi.Status(time.Now())
}

// touchPeer records a liveness contact for phi scoring and updates lastSeen.
func (g *Gossiper) touchPeer(peer *Peer) {
	if g.phi != nil {
		g.phi.Observe(peer.ID, time.Now())
	}
	peer.Touch()
}

// Tunables returns a copy of the current runtime gossip tunables snapshot.
func (g *Gossiper) Tunables() GossipTunables {
	if p := g.tunables.Load(); p != nil {
		return *p
	}
	return gossipTunablesFromConfig(g.cfg)
}

// ApplyTunablesPatch validates and atomically applies a partial tunables
// patch. An invalid candidate leaves the snapshot unchanged; an identical
// patch is a no-op. A successful change bumps Version and notifies the loops.
func (g *Gossiper) ApplyTunablesPatch(patch GossipTunablesPatch, source string) error {
	g.tunablesMu.Lock()
	defer g.tunablesMu.Unlock()

	cur := g.Tunables()
	next := cur.applyPatch(patch)
	if err := next.validate(); err != nil {
		return err
	}
	if next.equalValues(cur) {
		return nil
	}
	if source == "" {
		source = "runtime"
	}
	if len(source) > 64 {
		source = source[:64]
	}
	next.Source = common.SanitizeLog(source)
	next.Version = cur.Version + 1
	g.tunables.Store(&next)
	select {
	case g.tunablesChanged <- struct{}{}:
	default:
	}
	return nil
}

// OnJoin sets a callback invoked when a new peer joins the cluster.
func (g *Gossiper) OnJoin(fn func(peer *Peer)) {
	g.cbMu.Lock()
	g.onJoin = fn
	g.cbMu.Unlock()
}

// OnPeerStateChange registers an observer for peer degradation events
// (SUSPECT/OFFLINE). Multiple observers are allowed; recovery to ALIVE is not
// reported here.
//
// Observers run on the gossip loop, so implementations must be short and must
// not block: a slow observer delays dissemination for every peer. A panicking
// observer is recovered and logged rather than taking the loop down.
func (g *Gossiper) OnPeerStateChange(fn func(peerID int32, state PeerState)) {
	g.cbMu.Lock()
	g.stateObservers = append(g.stateObservers, fn)
	g.cbMu.Unlock()
}

// setPeerState transitions a peer and notifies observers on every actual change,
// including recovery back to ALIVE: lease failover consumes the degradation
// edge, hinted-handoff replay consumes the recovery edge. Observers receive the
// new state and must filter for what they care about.
// Returns true when the state actually changed.
func (g *Gossiper) setPeerState(peer *Peer, state PeerState) bool {
	if peer.State() == state {
		return false
	}
	peer.SetState(state)
	g.cbMu.RLock()
	observers := make([]func(int32, PeerState), len(g.stateObservers))
	copy(observers, g.stateObservers)
	g.cbMu.RUnlock()
	notifyStateObservers(peer.ID, state, observers)
	return true
}

// notifyStateObservers invokes each observer, isolating panics (Rule 37).
func notifyStateObservers(peerID int32, state PeerState, observers []func(int32, PeerState)) {
	for _, fn := range observers {
		func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("Gossip: peer state observer panicked for peer %d: %v (errno=%d)", peerID, r, syscall.EIO)
				}
			}()
			fn(peerID, state)
		}()
	}
}

// OnLeave sets a callback invoked when a peer leaves the cluster.
func (g *Gossiper) OnLeave(fn func(peerID int32)) {
	g.cbMu.Lock()
	g.onLeave = fn
	g.cbMu.Unlock()
}

// SetLoadProvider installs the sampler published to peers on every gossip
// interval (R11 step 1, #1261). Passing nil stops publication.
func (g *Gossiper) SetLoadProvider(fn func() PeerLoad) {
	g.cbMu.Lock()
	g.loadProvider = fn
	g.cbMu.Unlock()
}

// PeerAlive reports whether peerID is currently known as an alive peer (#1451).
func (g *Gossiper) PeerAlive(peerID int32) bool {
	p := g.transport.Peers().Get(peerID)
	return p != nil && p.State() == PeerStateAlive
}

// PeerLoad returns the last load report received from a peer.
func (g *Gossiper) PeerLoad(peerID int32) (PeerLoad, bool) {
	peer := g.transport.Peers().Get(peerID)
	if peer == nil {
		return PeerLoad{}, false
	}
	return peer.Load()
}

// broadcastLoad publishes the local load summary to the given peers.
func (g *Gossiper) broadcastLoad(peers []*Peer) {
	g.cbMu.RLock()
	provider := g.loadProvider
	cacheProvider := g.cacheProvider
	drainProvider := g.drainProvider
	placementProvider := g.placementProvider
	g.cbMu.RUnlock()
	if provider != nil {
		load := provider()
		rpc := &RPC{From: g.cfg.LocalID, Type: MsgLoad, Payload: load.Encode()}
		for _, peer := range peers {
			if err := g.transport.Send(peer.ID, rpc); err != nil {
				log.Printf("Gossip load to peer %d failed: %v (errno=%d)", peer.ID, err, syscall.EHOSTUNREACH)
			}
		}
	}
	if cacheProvider != nil {
		g.broadcastCache(peers, cacheProvider())
	}
	if drainProvider != nil && drainProvider() {
		rpc := &RPC{From: g.cfg.LocalID, Type: MsgDrain, Payload: EncodeDrainState(true)}
		for _, peer := range peers {
			if err := g.transport.Send(peer.ID, rpc); err != nil {
				log.Printf("Gossip drain state to peer %d failed: %v (errno=%d)", peer.ID, err, syscall.EHOSTUNREACH)
			}
		}
	}
	if placementProvider != nil {
		g.broadcastPlacement(peers, placementProvider())
	}
}

// SetDrainProvider installs the local self-drain state publisher (#1450).
func (g *Gossiper) SetDrainProvider(fn func() bool) {
	g.cbMu.Lock()
	g.drainProvider = fn
	g.cbMu.Unlock()
}

// SetDrainObserver installs the peer self-drain state observer (#1450).
func (g *Gossiper) SetDrainObserver(fn func(peerID int32, draining bool)) {
	g.cbMu.Lock()
	g.drainObserver = fn
	g.cbMu.Unlock()
}

// broadcastCache sends a bounded cache advertisement to peers when non-empty.
func (g *Gossiper) broadcastCache(peers []*Peer, hashes []string) {
	if len(hashes) == 0 {
		return
	}
	rpc := &RPC{From: g.cfg.LocalID, Type: MsgCache, Payload: EncodeCacheAdvertisement(hashes)}
	for _, peer := range peers {
		if err := g.transport.Send(peer.ID, rpc); err != nil {
			log.Printf("Gossip cache ad to peer %d failed: %v (errno=%d)", peer.ID, err, syscall.EHOSTUNREACH)
		}
	}
}

// SetCacheProvider installs the bounded cached-hash advertisement source (#1466).
func (g *Gossiper) SetCacheProvider(fn func() []string) {
	g.cbMu.Lock()
	g.cacheProvider = fn
	g.cbMu.Unlock()
}

// PeerCache returns the last advertised cached hashes for peerID.
func (g *Gossiper) PeerCache(peerID int32) []string {
	peer := g.transport.Peers().Get(peerID)
	if peer == nil {
		return nil
	}
	return peer.CachedHashes()
}

// SetScatterGather attaches a ScatterGather instance whose query RPCs will be
// routed by the gossiper's consumer loop.
func (g *Gossiper) SetScatterGather(sg *ScatterGather) {
	g.cbMu.Lock()
	g.scatterGather = sg
	g.cbMu.Unlock()
}

// SetLeaseManager attaches a LeaseManager instance whose lease RPCs will be
// routed by the gossiper's consumer loop.
func (g *Gossiper) SetLeaseManager(lm *LeaseManager) {
	g.cbMu.Lock()
	g.leaseManager = lm
	g.cbMu.Unlock()
}

// SetOPRFProvider attaches an OPRFProvider instance whose threshold-OPRF RPCs
// will be routed by the gossiper's consumer loop.
func (g *Gossiper) SetOPRFProvider(op *OPRFProvider) {
	g.cbMu.Lock()
	g.oprfProvider = op
	g.cbMu.Unlock()
}

// SetMetadataRPCProvider attaches a MetadataRPCProvider instance whose
// distributed metadata RPCs will be routed by the gossiper's consumer loop.
func (g *Gossiper) SetMetadataRPCProvider(m *MetadataRPCProvider) {
	g.cbMu.Lock()
	g.metadataRPC = m
	g.cbMu.Unlock()
}

// SetBlobPresenceProvider attaches a BlobPresenceProvider whose HasBlob probes
// will be routed by the gossiper's consumer loop (R11, #1260).
func (g *Gossiper) SetBlobPresenceProvider(p *BlobPresenceProvider) {
	g.cbMu.Lock()
	g.blobPresence = p
	g.cbMu.Unlock()
}

// Start launches the heartbeat, ping, and suspicion loops.
func (g *Gossiper) Start() {
	g.wg.Add(3)
	go g.heartbeatLoop()
	go g.pingLoop()
	go g.suspicionLoop()
}

// Stop signals the gossip loops to terminate and waits for them.
func (g *Gossiper) Stop() {
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	g.closed = true
	close(g.done)
	g.mu.Unlock()
	g.wg.Wait()
}

// runTunableLoop runs work on the snapshot heartbeat cadence, resetting the
// timer when a tunables reload arrives (#1449). It stops when the gossiper
// closes; callers keep their own panic guards.
func (g *Gossiper) runTunableLoop(work func()) {
	timer := time.NewTimer(g.Tunables().HeartbeatInterval)
	defer timer.Stop()
	for {
		select {
		case <-g.done:
			return
		case <-g.tunablesChanged:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(g.Tunables().HeartbeatInterval)
		case <-timer.C:
			timer.Reset(g.Tunables().HeartbeatInterval)
			work()
		}
	}
}

// heartbeatLoop periodically sends heartbeats to random peers.
func (g *Gossiper) heartbeatLoop() {
	defer g.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Gossip heartbeatLoop panic recovered: %v (errno=%d)", r, syscall.EIO)
		}
	}()
	g.runTunableLoop(g.sendHeartbeat)
}

// sendHeartbeat sends a heartbeat RPC with the current peer list to k random peers.
func (g *Gossiper) sendHeartbeat() {
	pm := g.transport.Peers()
	// Resolve the effective fanout from the current alive peer count so gossip
	// scales with cluster size unless an explicit fanout is configured
	// (issue #825).
	tun := g.Tunables()
	fanout := effectiveFanout(tun.Fanout, pm.AliveCount())
	peers := pm.RandomPeers(fanout, g.cfg.LocalID)
	if len(peers) == 0 {
		return
	}

	peerInfos := pm.PeerInfos()
	payload := &HeartbeatPayload{Peers: peerInfos, Caps: GossipCapHeartbeatGzip}
	encoded := payload.Encode()

	plainRPC := &RPC{
		From:    g.cfg.LocalID,
		Type:    MsgHeartbeat,
		Payload: encoded,
	}
	// #1618: compress once per heartbeat and only for peers that advertised
	// the capability; older peers keep receiving the plain payload.
	var gzipRPC *RPC
	if len(encoded) >= HeartbeatCompressThreshold {
		if gz, cerr := CompressHeartbeatPayload(encoded); cerr != nil {
			log.Printf("Gossip heartbeat compression failed: %v", cerr)
		} else if len(gz) < len(encoded) {
			gzipRPC = &RPC{From: g.cfg.LocalID, Type: MsgHeartbeatGzip, Payload: gz}
		}
	}

	g.broadcastLoad(peers)
	for _, peer := range peers {
		rpc := plainRPC
		if gzipRPC != nil && peer.HasCap(GossipCapHeartbeatGzip) {
			rpc = gzipRPC
			g.heartbeatsCompressed.Add(1)
		} else {
			g.heartbeatsPlain.Add(1)
		}
		if err := g.transport.Send(peer.ID, rpc); err != nil {
			log.Printf("Gossip heartbeat to peer %d failed: %v (errno=%d)", peer.ID, err, syscall.EHOSTUNREACH)
		}
	}
}

// HeartbeatStats reports heartbeat compression counters (#1618).
type HeartbeatStats struct {
	Compressed uint64
	Plain      uint64
	Rejected   uint64
}

// HeartbeatStats returns this gossiper's heartbeat compression counters.
func (g *Gossiper) HeartbeatStats() HeartbeatStats {
	return HeartbeatStats{
		Compressed: g.heartbeatsCompressed.Load(),
		Plain:      g.heartbeatsPlain.Load(),
		Rejected:   g.heartbeatsRejected.Load(),
	}
}

// pingLoop periodically sends direct pings to a random peer and waits for acks.
// If a direct ping times out, it triggers an indirect ping through K other peers.
func (g *Gossiper) pingLoop() {
	defer g.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Gossip pingLoop panic recovered: %v (errno=%d)", r, syscall.EIO)
		}
	}()

	g.runTunableLoop(g.sendPing)
}

// sendPing sends a direct ping to one random alive peer and waits for an ack.
// On timeout, it initiates an indirect ping through K other peers.
func (g *Gossiper) sendPing() {
	var pingID uint64
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Gossip sendPing panic recovered: %v (errno=%d)", r, syscall.EIO)
			if pingID != 0 {
				g.removePendingPing(pingID)
			}
		}
	}()

	tun := g.Tunables()
	peers := g.transport.Peers().RandomPeers(1, g.cfg.LocalID)
	if len(peers) == 0 {
		return
	}
	target := peers[0]
	pingID = (uint64(g.cfg.LocalID) << 32) | (g.nextPingID.Add(1) & 0xFFFFFFFF)
	now := time.Now().UnixNano()

	payload := &PingPayload{
		PingID:    pingID,
		TargetID:  target.ID,
		Timestamp: now,
	}
	rpc := &RPC{
		From:    g.cfg.LocalID,
		Type:    MsgPing,
		Payload: payload.Encode(),
	}

	pp := &pendingPing{
		pingID:   pingID,
		targetID: target.ID,
		sentAt:   time.Unix(0, now),
		ackCh:    make(chan struct{}, 1),
	}
	g.pendingMu.Lock()
	g.pendingPings[pingID] = pp
	g.pendingMu.Unlock()

	if err := g.transport.Send(target.ID, rpc); err != nil {
		log.Printf("Gossip ping to peer %d failed: %v (errno=%d)", target.ID, err, syscall.EHOSTUNREACH)
		g.removePendingPing(pingID)
		return
	}

	select {
	case <-pp.ackCh:
		g.recordPingSuccess(target, pp)
		g.removePendingPing(pingID)
	case <-time.After(tun.PingTimeout):
		if !g.sendIndirectPing(target.ID, pingID, now) {
			g.markSuspectIfAlive(target.ID, "ping failed, no helper contacted")
			g.removePendingPing(pingID)
			return
		}
		select {
		case <-pp.ackCh:
			g.recordPingSuccess(target, pp)
		case <-time.After(tun.PingTimeout):
			g.markSuspectIfAlive(target.ID, "ping + indirect ping ack timeout")
		case <-g.done:
			g.removePendingPing(pingID)
			return
		}
		g.removePendingPing(pingID)
	case <-g.done:
		g.removePendingPing(pingID)
		return
	}
}

// recordPingSuccess updates the RTT EWMA for an acknowledged ping.
func (g *Gossiper) recordPingSuccess(target *Peer, pp *pendingPing) {
	ewma := g.rtt.Update(target.ID, time.Since(pp.sentAt))
	target.SetRTT(ewma)
}

// markSuspectIfAlive downgrades an alive peer to suspect and audits why.
func (g *Gossiper) markSuspectIfAlive(peerID int32, reason string) {
	peer := g.transport.Peers().Get(peerID)
	if peer == nil || peer.State() != PeerStateAlive {
		return
	}
	g.setPeerState(peer, PeerStateSuspect)
	log.Printf("Gossip: peer %d marked SUSPECT (%s)", peerID, reason)
}

// sendIndirectPing asks K random peers to ping the target on our behalf.
// Returns true if at least one helper peer was successfully contacted.
func (g *Gossiper) sendIndirectPing(targetID int32, pingID uint64, timestamp int64) bool {
	tun := g.Tunables()
	peers := g.transport.Peers().RandomPeers(tun.IndirectPingCount, g.cfg.LocalID)
	if len(peers) == 0 {
		return false
	}

	payload := &PingPayload{
		PingID:    pingID,
		TargetID:  targetID,
		Timestamp: timestamp,
	}
	rpc := &RPC{
		From:    g.cfg.LocalID,
		Type:    MsgIndirectPing,
		Payload: payload.Encode(),
	}

	indirectAck := make(chan struct{}, len(peers))
	var wg sync.WaitGroup
	for _, peer := range peers {
		if peer.ID == targetID {
			continue
		}
		wg.Add(1)
		go func(pid int32) {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					log.Printf("Gossip indirect ping goroutine panic recovered: %v (errno=%d)", r, syscall.EIO)
				}
			}()
			if err := g.transport.Send(pid, rpc); err != nil {
				log.Printf("Gossip indirect ping via peer %d failed: %v (errno=%d)", pid, err, syscall.EHOSTUNREACH)
				return
			}
			indirectAck <- struct{}{}
		}(peer.ID)
	}
	wg.Wait()

	return len(indirectAck) > 0
}

// removePendingPing removes a pending ping entry safely.
func (g *Gossiper) removePendingPing(pingID uint64) {
	g.pendingMu.Lock()
	delete(g.pendingPings, pingID)
	g.pendingMu.Unlock()
}

// handlePing responds to a direct ping with an ack.
func (g *Gossiper) handlePing(rpc *RPC) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Gossip handlePing panic recovered: %v (errno=%d)", r, syscall.EIO)
		}
	}()
	payload, err := DecodePingPayload(rpc.Payload)
	if err != nil {
		log.Printf("Gossip: failed to decode ping from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}

	ackPayload := &PingPayload{
		PingID:    payload.PingID,
		TargetID:  g.cfg.LocalID,
		Timestamp: payload.Timestamp,
	}
	ackRPC := &RPC{
		From:    g.cfg.LocalID,
		Type:    MsgAck,
		Payload: ackPayload.Encode(),
	}
	if err := g.transport.Send(rpc.From, ackRPC); err != nil {
		log.Printf("Gossip ack to peer %d failed: %v (errno=%d)", rpc.From, err, syscall.EHOSTUNREACH)
	}

	if peer := g.transport.Peers().Get(rpc.From); peer != nil {
		g.touchPeer(peer)
		if peer.State() == PeerStateSuspect || peer.State() == PeerStateOffline {
			peer.SetState(PeerStateAlive)
			log.Printf("Gossip: peer %d restored to ALIVE via ping (was %d)", rpc.From, peer.State())
		}
	}
}

// handleAck matches an ack to a pending ping and signals the waiting goroutine.
// handleLoad records a peer's load report.
func (g *Gossiper) handleLoad(rpc *RPC) {
	load, err := DecodeLoadPayload(rpc.Payload)
	if err != nil {
		log.Printf("Gossip: bad load report from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}
	if peer := g.transport.Peers().Get(rpc.From); peer != nil {
		peer.SetLoad(*load)
	}
}

func (g *Gossiper) handleCache(rpc *RPC) {
	hashes, err := DecodeCacheAdvertisement(rpc.Payload)
	if err != nil {
		log.Printf("Gossip: bad cache advertisement from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}
	if peer := g.transport.Peers().Get(rpc.From); peer != nil {
		peer.SetCache(hashes)
	}
}

func (g *Gossiper) handleDrain(rpc *RPC) {
	draining, err := DecodeDrainState(rpc.Payload)
	if err != nil {
		log.Printf("Gossip: bad drain state from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}
	g.cbMu.RLock()
	obs := g.drainObserver
	g.cbMu.RUnlock()
	if obs != nil {
		obs(rpc.From, draining)
	}
}

func (g *Gossiper) broadcastPlacement(peers []*Peer, info PlacementInfo) {
	payload, perr := EncodePlacementInfo(info.Fingerprint, info.Epoch)
	if perr != nil {
		return
	}
	rpc := &RPC{From: g.cfg.LocalID, Type: MsgPlacement, Payload: payload}
	for _, peer := range peers {
		_ = g.transport.Send(peer.ID, rpc)
	}
}

// SetPlacementProvider installs the local placement fingerprint publisher (#1438).
func (g *Gossiper) SetPlacementProvider(fn func() PlacementInfo) {
	g.cbMu.Lock()
	g.placementProvider = fn
	g.cbMu.Unlock()
}

// SetPlacementObserver installs the peer placement fingerprint observer (#1438).
func (g *Gossiper) SetPlacementObserver(fn func(peerID int32, info PlacementInfo)) {
	g.cbMu.Lock()
	g.placementObserver = fn
	g.cbMu.Unlock()
}

func (g *Gossiper) handlePlacement(rpc *RPC) {
	info, err := DecodePlacementInfo(rpc.Payload)
	if err != nil {
		log.Printf("Gossip: bad placement info from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}
	g.cbMu.RLock()
	obs := g.placementObserver
	g.cbMu.RUnlock()
	if obs != nil {
		obs(rpc.From, info)
	}
}

func (g *Gossiper) handleAck(rpc *RPC) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Gossip handleAck panic recovered: %v (errno=%d)", r, syscall.EIO)
		}
	}()
	payload, err := DecodePingPayload(rpc.Payload)
	if err != nil {
		log.Printf("Gossip: failed to decode ack from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}

	g.pendingMu.Lock()
	pp, ok := g.pendingPings[payload.PingID]
	g.pendingMu.Unlock()
	if !ok {
		return
	}

	select {
	case pp.ackCh <- struct{}{}:
	default:
	}

	if peer := g.transport.Peers().Get(rpc.From); peer != nil {
		g.touchPeer(peer)
		if peer.State() == PeerStateSuspect || peer.State() == PeerStateOffline {
			peer.SetState(PeerStateAlive)
			log.Printf("Gossip: peer %d restored to ALIVE via ack (was %d)", rpc.From, peer.State())
		}
	}
}

// handleIndirectPing forwards a ping to the target peer on behalf of the requester.
// If the target acks, the ack is forwarded back to the original requester.
func (g *Gossiper) handleIndirectPing(rpc *RPC) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Gossip handleIndirectPing panic recovered: %v (errno=%d)", r, syscall.EIO)
		}
	}()
	payload, err := DecodePingPayload(rpc.Payload)
	if err != nil {
		log.Printf("Gossip: failed to decode indirect ping from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}

	targetPeer := g.transport.Peers().Get(payload.TargetID)
	if targetPeer == nil {
		return
	}

	pingRPC := &RPC{
		From:    g.cfg.LocalID,
		Type:    MsgPing,
		Payload: payload.Encode(),
	}
	if err := g.transport.Send(payload.TargetID, pingRPC); err != nil {
		log.Printf("Gossip indirect ping to target %d failed: %v (errno=%d)", payload.TargetID, err, syscall.EHOSTUNREACH)
		return
	}

	indirectPP := &pendingPing{
		pingID:   payload.PingID,
		targetID: payload.TargetID,
		sentAt:   time.Unix(0, payload.Timestamp),
		ackCh:    make(chan struct{}, 1),
	}
	g.pendingMu.Lock()
	g.pendingPings[payload.PingID] = indirectPP
	g.pendingMu.Unlock()

	tun := g.Tunables()
	select {
	case <-indirectPP.ackCh:
		ackPayload := &PingPayload{
			PingID:    payload.PingID,
			TargetID:  payload.TargetID,
			Timestamp: payload.Timestamp,
		}
		ackRPC := &RPC{
			From:    g.cfg.LocalID,
			Type:    MsgAck,
			Payload: ackPayload.Encode(),
		}
		if err := g.transport.Send(rpc.From, ackRPC); err != nil {
			log.Printf("Gossip: failed to forward indirect ping ack to peer %d: %v (errno=%d)", rpc.From, err, syscall.EHOSTUNREACH)
		}
		g.removePendingPing(payload.PingID)
	case <-time.After(tun.PingTimeout):
		g.removePendingPing(payload.PingID)
	case <-g.done:
		g.removePendingPing(payload.PingID)
	}
}

// suspicionLoop periodically checks for peers that haven't sent heartbeats
// within the suspicion timeout window and marks them suspect or offline.
func (g *Gossiper) suspicionLoop() {
	defer g.wg.Done()
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Gossip suspicionLoop panic recovered: %v (errno=%d)", r, syscall.EIO)
		}
	}()

	g.runTunableLoop(g.checkSuspicion)
}

// checkSuspicion marks peers as suspect or offline based on last seen time.
// Suspicion timeouts are adapted per-peer using RTT EWMA when available.
func (g *Gossiper) checkSuspicion() {
	tun := g.Tunables()
	now := time.Now()
	enforcePhi := g.phi != nil && g.phi.cfg.Mode == PhiModeEnforce
	for _, p := range g.transport.Peers().All() {
		if p.ID == g.cfg.LocalID {
			continue
		}
		g.evaluatePeerSuspicion(p, now, g.adaptiveTimeoutFor(p.ID, tun.SuspicionTimeout), enforcePhi)
	}
}

// evaluatePeerSuspicion runs the existing timeout transitions and the
// optional phi input for one peer.
func (g *Gossiper) evaluatePeerSuspicion(p *Peer, now time.Time, timeout time.Duration, enforcePhi bool) {
	elapsed := now.Sub(p.LastSeen())
	switch p.State() {
	case PeerStateAlive:
		if elapsed > timeout {
			g.setPeerState(p, PeerStateSuspect)
			log.Printf("Gossip: peer %d marked SUSPECT (last seen %v ago, timeout=%v)", p.ID, elapsed, timeout)
		}
	case PeerStateSuspect:
		if elapsed > 2*timeout {
			g.setPeerState(p, PeerStateOffline)
			log.Printf("Gossip: peer %d marked OFFLINE (last seen %v ago, timeout=%v)", p.ID, elapsed, timeout)
			g.cbMu.RLock()
			onLeave := g.onLeave
			g.cbMu.RUnlock()
			if onLeave != nil {
				onLeave(p.ID)
			}
		}
	}
	if g.phi == nil {
		return
	}
	dec := g.phi.Evaluate(p.ID, now, enforcePhi)
	if enforcePhi && dec.Suspect && p.State() == PeerStateAlive {
		g.setPeerState(p, PeerStateSuspect)
		log.Printf("Gossip: peer %d marked SUSPECT (phi=%.2f > %.2f)", p.ID, dec.Phi, g.phi.cfg.Threshold)
	}
}

// adaptiveTimeout returns the suspicion timeout for a peer, adjusted by RTT.
// If no RTT data is available, falls back to the live snapshot suspicion base.
func (g *Gossiper) adaptiveTimeout(peerID int32) time.Duration {
	return g.adaptiveTimeoutFor(peerID, g.Tunables().SuspicionTimeout)
}

// adaptiveTimeoutFor uses an explicit suspicion base so a check pass stays
// consistent when a tunables reload lands mid-loop.
func (g *Gossiper) adaptiveTimeoutFor(peerID int32, base time.Duration) time.Duration {
	rtt := g.rtt.Get(peerID)
	if rtt <= 0 {
		return base
	}
	adaptive := rtt * 10
	if adaptive < base {
		return base
	}
	if adaptive > 5*base {
		return 5 * base
	}
	return adaptive
}

// HandleRPC processes an incoming gossip RPC. It should be called for each
// RPC received from the transport's Consume() channel.
func (g *Gossiper) HandleRPC(rpc *RPC) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Gossip HandleRPC panic recovered: %v (errno=%d)", r, syscall.EIO)
		}
	}()
	switch rpc.Type {
	case MsgHeartbeat:
		g.handleHeartbeat(rpc)
	case MsgHeartbeatGzip:
		g.handleHeartbeatGzip(rpc)
	case MsgMembership:
		g.handleMembership(rpc)
	case MsgSuspect:
		g.handleSuspect(rpc)
	case MsgPing:
		g.handlePing(rpc)
	case MsgAck:
		g.handleAck(rpc)
	case MsgIndirectPing:
		g.handleIndirectPing(rpc)
	case MsgLoad:
		g.handleLoad(rpc)
	case MsgCache:
		g.handleCache(rpc)
	case MsgDrain:
		g.handleDrain(rpc)
	case MsgPlacement:
		g.handlePlacement(rpc)
	case MsgQuery, MsgQueryResponse:
		g.cbMu.RLock()
		sg := g.scatterGather
		g.cbMu.RUnlock()
		if sg != nil {
			sg.HandleRPC(rpc)
		}
	case MsgLeaseRequest, MsgLeaseGrant, MsgLeaseRelease:
		g.cbMu.RLock()
		lm := g.leaseManager
		g.cbMu.RUnlock()
		if lm != nil {
			lm.HandleLeaseRPC(rpc)
		}
	case MsgOPRFEvalRequest, MsgOPRFEvalResponse:
		g.cbMu.RLock()
		op := g.oprfProvider
		g.cbMu.RUnlock()
		if op != nil {
			op.HandleRPC(rpc)
		}
	case MsgPutMetadata, MsgPutMetadataResponse, MsgResolveMetadata, MsgResolveMetadataResponse, MsgReplicateMetadata, MsgReplicateMetadataResponse:
		g.cbMu.RLock()
		mr := g.metadataRPC
		g.cbMu.RUnlock()
		if mr != nil {
			mr.HandleRPC(rpc)
		}
	case MsgHasBlob, MsgHasBlobResponse:
		g.cbMu.RLock()
		bp := g.blobPresence
		g.cbMu.RUnlock()
		if bp != nil {
			bp.HandleRPC(rpc)
		}
	}
}

// handleHeartbeat merges the peer list from the heartbeat into the local peer map.
func (g *Gossiper) handleHeartbeat(rpc *RPC) {
	payload, err := DecodeHeartbeatPayload(rpc.Payload)
	if err != nil {
		log.Printf("Gossip: failed to decode heartbeat from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}
	g.handleHeartbeatPayload(rpc.From, payload)
}

// handleHeartbeatGzip inflates and processes a compressed heartbeat (#1618).
// Malformed or oversized compressed payloads are rejected and counted.
func (g *Gossiper) handleHeartbeatGzip(rpc *RPC) {
	plain, err := DecompressHeartbeatPayload(rpc.Payload)
	if err != nil {
		g.heartbeatsRejected.Add(1)
		log.Printf("Gossip: rejected compressed heartbeat from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}
	payload, err := DecodeHeartbeatPayload(plain)
	if err != nil {
		g.heartbeatsRejected.Add(1)
		log.Printf("Gossip: failed to decode compressed heartbeat from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}
	g.handleHeartbeatPayload(rpc.From, payload)
}

// handleHeartbeatPayload records the sender's advertised gossip capabilities
// and processes the decoded membership entries (#1618).
func (g *Gossiper) handleHeartbeatPayload(from int32, payload *HeartbeatPayload) {
	g.recordSenderCaps(from, payload.Caps)

	if len(payload.Peers) > MaxPeersInHeartbeat {
		log.Printf("Gossip: heartbeat from peer %d contains %d peers, truncating to %d (errno=%d)",
			from, len(payload.Peers), MaxPeersInHeartbeat, syscall.E2BIG)
		payload.Peers = payload.Peers[:MaxPeersInHeartbeat]
	}

	for _, pi := range payload.Peers {
		if pi.ID == g.cfg.LocalID {
			continue
		}
		if g.transport.Peers().Get(pi.ID) == nil {
			peer := NewPeer(pi.ID, pi.Addr)
			g.transport.Peers().Add(peer)
			log.Printf("Gossip: discovered new peer %d at %s via heartbeat from %d", pi.ID, pi.Addr, from)
			g.cbMu.RLock()
			onJoin := g.onJoin
			g.cbMu.RUnlock()
			if onJoin != nil {
				onJoin(peer)
			}
			g.connectToPeer(peer)
		}
	}

	if peer := g.transport.Peers().Get(from); peer != nil {
		g.touchPeer(peer)
		if peer.State() == PeerStateSuspect || peer.State() == PeerStateOffline {
			peer.SetState(PeerStateAlive)
			log.Printf("Gossip: peer %d restored to ALIVE via heartbeat (was %d)", from, peer.State())
		}
	}
}

// recordSenderCaps learns a peer's advertised gossip capabilities (#1618).
func (g *Gossiper) recordSenderCaps(from int32, caps uint32) {
	if caps == 0 {
		return
	}
	if sender := g.transport.Peers().Get(from); sender != nil {
		sender.SetCaps(caps)
	}
}

// handleMembership processes a membership update (new node join/leave announcement).
func (g *Gossiper) handleMembership(rpc *RPC) {
	payload, err := DecodeHeartbeatPayload(rpc.Payload)
	if err != nil {
		log.Printf("Gossip: failed to decode membership from peer %d: %v (errno=%d)", rpc.From, err, syscall.EBADMSG)
		return
	}

	if len(payload.Peers) > MaxPeersInHeartbeat {
		log.Printf("Gossip: membership from peer %d contains %d peers, truncating to %d (errno=%d)",
			rpc.From, len(payload.Peers), MaxPeersInHeartbeat, syscall.E2BIG)
		payload.Peers = payload.Peers[:MaxPeersInHeartbeat]
	}

	for _, pi := range payload.Peers {
		if pi.ID == g.cfg.LocalID {
			continue
		}
		if g.transport.Peers().Get(pi.ID) == nil {
			peer := NewPeer(pi.ID, pi.Addr)
			g.transport.Peers().Add(peer)
			log.Printf("Gossip: new peer %d joined via membership update from %d", pi.ID, rpc.From)
			g.cbMu.RLock()
			onJoin := g.onJoin
			g.cbMu.RUnlock()
			if onJoin != nil {
				onJoin(peer)
			}
			g.connectToPeer(peer)
		}
	}
}

// handleSuspect processes a suspicion announcement about a peer.
func (g *Gossiper) handleSuspect(rpc *RPC) {
	if len(rpc.Payload) < 4 {
		log.Printf("Gossip: suspect RPC from peer %d has short payload (len=%d, errno=%d)",
			rpc.From, len(rpc.Payload), syscall.EBADMSG)
		return
	}
	suspectID := int32(0)
	suspectID |= int32(rpc.Payload[0]) << 24
	suspectID |= int32(rpc.Payload[1]) << 16
	suspectID |= int32(rpc.Payload[2]) << 8
	suspectID |= int32(rpc.Payload[3])

	if suspectID == g.cfg.LocalID {
		return
	}

	if peer := g.transport.Peers().Get(suspectID); peer != nil {
		if peer.State() == PeerStateAlive {
			g.setPeerState(peer, PeerStateSuspect)
			log.Printf("Gossip: peer %d marked SUSPECT via announcement from %d", suspectID, rpc.From)
		}
	}
}

// connectToPeer attempts to establish an outbound connection to a peer that was
// discovered via gossip but added to the peer map without a live connection.
// Dialing is non-blocking for the caller so the consumer loop is not stalled
// when a heartbeat announces many new peers.
func (g *Gossiper) connectToPeer(peer *Peer) {
	if peer == nil || peer.Conn() != nil {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("Gossip connectToPeer panic recovered: %v (errno=%d)", r, syscall.EIO)
			}
		}()
		if err := g.transport.Connect(peer); err != nil {
			log.Printf("Gossip: failed to connect to discovered peer %d at %s: %v (errno=%d)", peer.ID, peer.Addr, err, syscall.EHOSTUNREACH)
		}
	}()
}

// AnnounceJoin sends a membership announcement to all peers about a newly joined node.
func (g *Gossiper) AnnounceJoin(newPeer *Peer) {
	payload := &HeartbeatPayload{
		Peers: []PeerInfo{{ID: newPeer.ID, Addr: newPeer.Addr}},
	}
	rpc := &RPC{
		From:    g.cfg.LocalID,
		Type:    MsgMembership,
		Payload: payload.Encode(),
	}
	g.transport.Broadcast(rpc)
}

// AnnounceSuspect sends a suspicion announcement about a peer to all other peers.
func (g *Gossiper) AnnounceSuspect(peerID int32) {
	payload := make([]byte, 4)
	payload[0] = byte(peerID >> 24)
	payload[1] = byte(peerID >> 16)
	payload[2] = byte(peerID >> 8)
	payload[3] = byte(peerID)

	rpc := &RPC{
		From:    g.cfg.LocalID,
		Type:    MsgSuspect,
		Payload: payload,
	}
	g.transport.Broadcast(rpc)
}

// Run starts the gossiper and processes incoming RPCs until Stop is called.
// This is a convenience method that combines Start() with a consume loop.
func (g *Gossiper) Run() {
	g.Start()

	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		defer func() {
			if r := recover(); r != nil {
				log.Printf("Gossip consumer loop panic recovered: %v (errno=%d)", r, syscall.EIO)
			}
		}()
		for {
			select {
			case <-g.done:
				return
			case rpc := <-g.transport.Consume():
				g.HandleRPC(&rpc)
			}
		}
	}()
}

// Close stops the gossiper. Alias for Stop() for io.Closer compatibility.
func (g *Gossiper) Close() error {
	g.Stop()
	return nil
}

// Ensure syscall is referenced for error wrapping.
var _ = syscall.EIO
