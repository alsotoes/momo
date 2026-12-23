package server

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/client"
	"github.com/alsotoes/momo/src/common"
	momocrypto "github.com/alsotoes/momo/src/crypto"
	"github.com/alsotoes/momo/src/metrics"
	"github.com/alsotoes/momo/src/p2p"
	"github.com/alsotoes/momo/src/replication_order"
	"github.com/alsotoes/momo/src/storage"
	"github.com/alsotoes/momo/src/transport"
)

// daemonRuntime holds everything one server daemon builds at boot and shares
// between its accept loop and per-connection handlers (#1395).
type daemonRuntime struct {
	cfg      common.Configuration
	serverId int
	state    *ReplicationState
	daemons  []*common.Daemon
	factory  *transport.ProtocolFactory

	server     transport.MomoListener
	store      storage.Store
	rebuildSrc *DaemonRebuildSource

	metrics     *MetricsCollector
	rotationMgr *common.RotationManager
	keyDB       io.Closer

	scatterGather *p2p.ScatterGather
	leaseManager  *p2p.LeaseManager
	oprfProvider  *p2p.OPRFProvider
	gossip        *p2p.Gossiper
	oprfService   transport.OPRFService

	concurrency AdaptiveConcurrencyController
	cmap        *common.ClusterMap

	orderObserver    dataPathObserver
	orderSampleCount atomic.Uint64

	autoDrain            *autoDrainController
	selfDrained          atomic.Bool
	placementFingerprint string
	placementEpoch       uint64
	placementMismatch    atomic.Bool

	handlersWG sync.WaitGroup
	closeOnce  sync.Once

	sizeBucketWarnOnce sync.Once
}

// newDaemonRuntime validates the node, opens storage and the listener, then
// returns a runtime ready to Run. On error it releases whatever was opened.
func newDaemonRuntime(ctx context.Context, cfg common.Configuration, serverId int, state *ReplicationState) (*daemonRuntime, error) {
	daemons := cfg.Daemons
	if serverId < 0 || serverId >= len(daemons) {
		return nil, fmt.Errorf("server id out of range")
	}
	rt := &daemonRuntime{
		cfg:           cfg,
		state:         state,
		serverId:      serverId,
		daemons:       daemons,
		factory:       transport.NewProtocolFactory(cfg),
		orderObserver: replicationOrderDataPathObserver{},
	}
	if err := rt.openStorage(ctx); err != nil {
		rt.Close()
		return nil, err
	}
	if err := rt.listen(); err != nil {
		rt.Close()
		return nil, err
	}
	return rt, nil
}

// openStorage derives the at-rest key, builds the rebuild source, opens the
// store, starts rebalancing, and seeds tenancy.
func (rt *daemonRuntime) openStorage(ctx context.Context) error {
	encKeyHex := ""
	if rt.cfg.Global.EncryptionEnabled {
		masterKey, decErr := hex.DecodeString(rt.cfg.Global.EncryptionKey)
		if decErr != nil {
			return fmt.Errorf("failed to decode encryption key: %v: %w", decErr, syscall.EINVAL)
		}
		atRestKey, kErr := momocrypto.DeriveKey(masterKey, rt.cfg.Global.EncryptionTenant, momocrypto.DomainAtRest)
		if kErr != nil {
			return fmt.Errorf("failed to derive at-rest key: %w", kErr)
		}
		encKeyHex = hex.EncodeToString(atRestKey)
	}

	// Initialize R2 self-heal rebuild source (Rule 74, #930).
	// A nil source leaves degraded read and the rebuild loop inert (single-node / legacy behavior).
	if (rt.cfg.Storage.RebuildInterval > 0 || rt.cfg.LoadRedirect.Enabled) && rt.cfg.Global.ReplicationFactor > 1 {
		rt.rebuildSrc = NewDaemonRebuildSource(rt.serverId, rt.daemons, rt.cfg, rt.cfg.Global.ReplicationFactor)
		log.Printf("R2: Self-heal rebuild enabled (interval=%ds, workers=%d, degraded_read=%v)",
			rt.cfg.Storage.RebuildInterval, rt.cfg.Storage.RebuildWorkers, rt.cfg.Storage.DegradedRead)
	}

	store, err := storage.NewStoreWithRebuild(rt.cfg.Storage, rt.daemons[rt.serverId], encKeyHex, rt.rebuildSrc, rt.cfg.Global.ReplicationFactor)
	if err != nil {
		return fmt.Errorf("failed to initialize storage: %w", err)
	}
	rt.store = store
	if cs, ok := store.(*storage.CASStore); ok {
		if qerr := cs.SetReadQuorum(rt.cfg.Consistency.ReadQuorum); qerr != nil {
			return qerr
		}
		if qerr := cs.EnableRecoveryQoS(rt.cfg.RecoveryQoS); qerr != nil {
			return qerr
		}
		// #1577: [pins] auto-pin policy for new writes in the configured
		// namespace prefixes.
		if perr := cs.SetPinPolicy(rt.cfg.Pins.Prefixes, rt.cfg.Pins.ExpiryDays); perr != nil {
			return perr
		}
	}
	if rt.cfg.Cache.Enabled {
		if cs, ok := store.(*storage.CASStore); ok {
			cs.EnableReadCache(rt.cfg.Cache.MaxBytes, time.Duration(rt.cfg.Cache.TTLSeconds)*time.Second)
		}
	}

	rt.startRebalance(ctx, store)
	return rt.seedTenancy(store)
}

// startRebalance enables R11 shedding only when degraded read is available.
func (rt *daemonRuntime) startRebalance(ctx context.Context, store storage.Store) {
	// R11: shedding removes local bytes while metadata stays, so reads depend
	// on the survivor fallback — never enable it without degraded read.
	cs, ok := store.(*storage.CASStore)
	if !ok || rt.rebuildSrc == nil || !rt.cfg.Rebalance.Enabled {
		return
	}
	if !rt.cfg.Storage.DegradedRead {
		log.Printf("AUDIT: [rebalance] enabled requires storage degraded_read=true; rebalance disabled")
		return
	}
	rt.rebuildSrc.SetStore(cs)
	rt.rebuildSrc.SetBandwidthLimit(rt.cfg.Rebalance.MaxBandwidthMbps)
	if rt.cfg.Rebalance.AccessHeatEnabled {
		cs.EnableAccessHeat()
	}
	startRebalanceLoop(ctx, cs, rt.rebuildSrc, rt.rebuildSrc.cmap, rt.serverId, rt.cfg.Global.ReplicationFactor, rt.cfg.Rebalance)
}

// seedTenancy declares configured tenants and ACLs before the listener opens.
func (rt *daemonRuntime) seedTenancy(store storage.Store) error {
	// R8 (#1325): the tenancy layers read state nothing used to write, so the
	// declared tenants and bucket ACLs are seeded before the listener opens. A
	// failure here is fatal: running with unusable tenancy would deny every
	// tenant while looking healthy.
	cs, ok := store.(*storage.CASStore)
	if !ok {
		return nil
	}
	if err := bootstrapTenancy(cs, rt.cfg); err != nil {
		return fmt.Errorf("tenancy bootstrap failed: %w", err)
	}
	return nil
}

// listen opens the client-facing listener.
func (rt *daemonRuntime) listen() error {
	server, err := rt.factory.Listen(rt.daemons[rt.serverId].Host)
	if err != nil {
		return fmt.Errorf("Error listening: %v", err)
	}
	rt.server = server
	return nil
}

// Close releases resources in the original defer order: key registry, then
// in-flight handlers, then the listener, then the store.
func (rt *daemonRuntime) Close() {
	if rt.keyDB != nil {
		if cerr := rt.keyDB.Close(); cerr != nil {
			log.Printf("⚠️ Failed to close key registry DB: %v", cerr)
		}
	}
	rt.handlersWG.Wait()
	rt.closeServer()
	if rt.store != nil {
		_ = rt.store.Close()
	}
}

// closeServer closes the listener at most once.
func (rt *daemonRuntime) closeServer() {
	rt.closeOnce.Do(func() {
		if rt.server != nil {
			_ = rt.server.Close()
		}
	})
}

// Run starts the daemon: shutdown watcher, telemetry, cluster services, then
// the accept loop.
func (rt *daemonRuntime) Run(ctx context.Context) error {
	go rt.awaitShutdown(ctx)

	log.Printf("Server primary Daemon started... at %s using %s", rt.daemons[rt.serverId].Host, rt.cfg.Global.Protocol)
	log.Printf("...Waiting for connections...")

	rt.startTelemetry(ctx)
	if !rt.startCluster(ctx) {
		return nil
	}
	rt.startAutoDrain(ctx)
	return rt.acceptLoop(ctx)
}

// startAutoDrain starts the opt-in apoptosis controller (#1450). Disabled by default.
func (rt *daemonRuntime) startAutoDrain(ctx context.Context) {
	if !rt.cfg.AutoDrain.Enabled {
		return
	}
	mark := func(drained bool) {
		if rt.cmap != nil && rt.serverId >= 0 && rt.serverId < len(rt.cmap.Nodes) && rt.cmap.Nodes[rt.serverId] != nil {
			rt.cmap.Nodes[rt.serverId].Drained.Store(drained)
		}
	}
	ctrl := newAutoDrainController(rt.cfg.AutoDrain, newAutoDrainSampler(rt.store, rt.metrics), mark, rt.autoDrainMigrate, func() {
		rt.selfDrained.Store(true)
		rt.closeServer()
	}, rt.metrics)
	rt.autoDrain = ctrl
	rt.metrics.SetAutoDrainStatus(ctrl.Status)
	if rt.gossip != nil {
		rt.gossip.SetDrainProvider(ctrl.Draining)
	}
	go ctrl.Run(ctx)
}

// observePeerDrain updates the local placement map when a peer advertises
// self-drain state over gossip (#1450).
// observePeerPlacement compares a peer fingerprint against local placement and
// surfaces mismatches without hiding reads (#1438).
func (rt *daemonRuntime) observePeerPlacement(peerID int32, info p2p.PlacementInfo) {
	if rt.placementFingerprint == "" || info.Fingerprint == "" {
		return
	}
	if info.Fingerprint != rt.placementFingerprint || info.Epoch != rt.placementEpoch {
		if !rt.placementMismatch.Swap(true) {
			log.Printf("AUDIT: placement mismatch from peer %d (local=%s@%d peer=%s@%d); refusing new writes", peerID, rt.placementFingerprint, rt.placementEpoch, info.Fingerprint, info.Epoch)
		}
		if rt.metrics != nil {
			rt.metrics.SetPlacementStatus(rt.placementFingerprint, true)
		}
	}
}

func (rt *daemonRuntime) observePeerDrain(peerID int32, draining bool) {
	if rt.cmap == nil || peerID < 0 || int(peerID) >= len(rt.cmap.Nodes) {
		return
	}
	if n := rt.cmap.Nodes[peerID]; n != nil {
		n.Drained.Store(draining)
	}
}

// autoDrainMigrate runs bounded placement migration passes until local blobs
// are no longer owned (or ctx times out).
func (rt *daemonRuntime) autoDrainMigrate(ctx context.Context) error {
	cs, ok := rt.store.(*storage.CASStore)
	if !ok || rt.rebuildSrc == nil || rt.rebuildSrc.cmap == nil {
		return nil
	}
	rt.rebuildSrc.SetStore(cs)
	rc := rt.cfg.Rebalance
	if rc.MaxShedPerCycle <= 0 {
		rc.MaxShedPerCycle = 64
	}
	runner := newRebalanceRunner(cs, rt.rebuildSrc, rt.rebuildSrc.cmap, rt.serverId, rt.cfg.Global.ReplicationFactor, rc)
	for pass := 0; pass < 16; pass++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		moved, err := runner.placementRebalanceCycle(ctx)
		if err != nil {
			return err
		}
		if moved == 0 {
			return nil
		}
	}
	return fmt.Errorf("auto-drain migration exceeded pass bound: %w", syscall.ETIMEDOUT)
}

// awaitShutdown closes the listener when the context is canceled.
func (rt *daemonRuntime) awaitShutdown(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in Daemon shutdown handler: %v", r)
		}
	}()
	<-ctx.Done()
	rt.closeServer()
}

// startTelemetry brings up metrics, secrets, housekeeping, and admission
// telemetry. It never fails the daemon; individual features degrade.
func (rt *daemonRuntime) startTelemetry(ctx context.Context) {
	rt.metrics = NewMetricsCollector()
	rt.metrics.SetPlacementStatus(rt.placementFingerprint, rt.placementMismatch.Load())
	if rt.state != nil {
		rt.metrics.SetReplicationStateTelemetry(rt.state.telemetry)
	}
	if rt.rebuildSrc != nil {
		rt.rebuildSrc.SetMetrics(rt.metrics)
	}

	metricsHost := rt.daemons[rt.serverId].MetricsBindHost
	if metricsHost == "" {
		metricsHost = rt.cfg.Metrics.PrometheusBindHost
	}
	metricsPort := rt.daemons[rt.serverId].MetricsBindPort
	if metricsPort == 0 {
		metricsPort = rt.cfg.Metrics.PrometheusPort
	}

	rotationMgr, keyDB := initSecretsManager(ctx, rt.cfg, rt.daemons[rt.serverId].Data)
	rt.rotationMgr = rotationMgr
	if keyDB != nil {
		rt.keyDB = keyDB
	}
	go startSecretsReloadWatcher(ctx, rt.rotationMgr)

	if ssp, ok := rt.store.(storageStatsProvider); ok {
		rt.metrics.SetStorageStats(ssp)
	}
	_ = startBackgroundMaintenance(ctx, rt.cfg, rt.daemons[rt.serverId].Data, rt.store, rt.metrics)
	rt.metrics.SetLatencyHistogramsEnabled(rt.cfg.Metrics.EnableLatencyHistograms)
	rt.metrics.SetLearnedState(func() *LearnedState {
		return buildLearnedState(rt.cfg, rt.serverId)
	})
	StartMetricsServer(ctx, metricsHost, metricsPort, rt.metrics, rt.reloadFn(ctx), rt.cfg.Metrics.AdminToken)

	// R10 Phase 2 (#938): lifecycle background worker. Applies expiration and
	// transition rules to the configured bucket on a fixed interval.
	if rt.cfg.S3.LifecycleWorkerInterval > 0 && rt.cfg.Storage.S3Bucket != "" {
		startLifecycleWorker(ctx, rt.store, rt.cfg.Storage.S3Bucket, rt.cfg.S3.LifecycleWorkerInterval)
	}

	// 🛡️ Zero-Crash: Log a warning if the cluster cannot meet the desired durability goal.
	if rt.cfg.Global.ReplicationFactor > len(rt.daemons) {
		log.Printf("⚠️ WARNING: Desired replication factor (%d) exceeds available node count (%d). Data will be stored in DEGRADED mode.", rt.cfg.Global.ReplicationFactor, len(rt.daemons))
	}
}

// applyTunablesPatch decodes a bounded JSON gossip-tunables patch and applies
// it atomically (#1449). Unknown fields and invalid bounds are rejected as
// EINVAL; the snapshot is unchanged on any error.
func (rt *daemonRuntime) applyTunablesPatch(body []byte) error {
	if rt.gossip == nil {
		return syscall.ENOENT
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return fmt.Errorf("empty tunables payload: %w", syscall.EINVAL)
	}
	var patch p2p.GossipTunablesPatch
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&patch); err != nil {
		return fmt.Errorf("decode tunables patch: %w: %w", syscall.EINVAL, err)
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return fmt.Errorf("trailing data after tunables patch: %w", syscall.EINVAL)
	}
	return rt.gossip.ApplyTunablesPatch(patch, "admin")
}

// reloadFn builds the /reload-secrets callback, or nil when R9 is disabled.
func (rt *daemonRuntime) reloadFn(ctx context.Context) func() error {
	if rt.rotationMgr == nil {
		return nil
	}
	return func() (err error) {
		// Reload re-reads the provider chain into the key registry. It does
		// not rotate anything (#1329), and its error must reach the caller.
		common.RecoverErr("secrets reload", &err)
		return rt.rotationMgr.Reload(ctx)
	}
}

// startCluster wires the cluster map, P2P handles, OPRF service, and admission
// controller. It returns false when the daemon must stop silently (OPRF init).
func (rt *daemonRuntime) startCluster(ctx context.Context) bool {
	// ⚡ Bolt: Pre-build the ClusterMap during boot to avoid per-request allocations.
	rt.cmap = common.NewClusterMap(rt.daemons)
	rt.cmap.TreePlacement = rt.cfg.Global.PlacementCrushTree
	rt.cmap.TieringEnabled = rt.cfg.Tiering.Enabled
	rt.cmap.PreferredTier = rt.cfg.Tiering.PreferredTier
	rt.placementFingerprint = common.PlacementFingerprint(rt.cmap)
	rt.placementEpoch = rt.cfg.Global.PlacementEpoch

	var loadSampler func() p2p.PeerLoad
	if rt.cfg.P2P.Enabled {
		loadSampler = newLoadSampler(rt.store, rt.metrics)
		if rt.cfg.ReplicationOrder.Enabled && rt.cfg.ReplicationOrder.GossipAggregation {
			loadSampler = withGossipModeDigest(loadSampler)
		}
		rt.scatterGather, rt.leaseManager, rt.oprfProvider, rt.gossip = bootstrapP2P(ctx, rt.cfg, rt.serverId, rt.daemons, rt.store, rt.rebuildSrc, loadSampler)
	}
	if rt.gossip != nil {
		rt.gossip.SetDrainObserver(rt.observePeerDrain)
		rt.gossip.SetPlacementProvider(func() p2p.PlacementInfo {
			return p2p.PlacementInfo{Fingerprint: rt.placementFingerprint, Epoch: rt.placementEpoch}
		})
		rt.gossip.SetPlacementObserver(rt.observePeerPlacement)
		rt.metrics.SetGossipTunables(rt.gossip.Tunables)
		rt.metrics.SetGossipHeartbeatStats(rt.gossip.HeartbeatStats)
		rt.metrics.SetReloadTunables(rt.applyTunablesPatch)
		if st := rt.gossip.PhiStatus(); st.Mode != p2p.PhiModeOff {
			rt.metrics.SetPhiStatus(rt.gossip.PhiStatus)
		}
	}
	rt.wireCacheAndRedirect(loadSampler)
	if rt.scatterGather != nil {
		rt.metrics.SetClusterStats(newP2PClusterStats(rt.scatterGather, rt.leaseManager))
	}

	if rt.cfg.Global.OPRFEnabled {
		svc, sErr := newDaemonOPRFService(rt.daemons[rt.serverId], rt.oprfProvider, rt.cfg.Global.OPRFThreshold)
		if sErr != nil {
			log.Printf("Failed to initialize OPRF service: %v", sErr)
			return false
		}
		rt.oprfService = svc
	}

	// 🛡️ Epigenetics & Homeostasis (Principles 6 & 10 in ADAPTIVE_SYSTEMS.md):
	// Probe host constraints on boot and dynamically control connection admission.
	rt.concurrency = NewAdaptiveConcurrencyControllerFromConfig(rt.cfg, homeostasisThresholds(rt.cfg))
	if reporter, ok := rt.concurrency.(interface{ CapacitySnapshot() ConnectionCapacityInfo }); ok {
		rt.metrics.SetConnectionCapacity(reporter.CapacitySnapshot)
	}
	log.Printf("Epigenetic Concurrency Initialized: capacity=%d slots", rt.concurrency.Capacity())
	// Homeostatic admission (#1145): feed CPU/memory pressure so the limit
	// tracks load instead of staying at the boot-time capacity.
	hostMetrics := &metrics.RealSystemMetrics{}
	startConcurrencyHomeostasis(ctx, rt.concurrency, func() (float64, float64) {
		return metrics.HostPressure(hostMetrics)
	}, homeostasisInterval(rt.cfg))
	return true
}

// wireCacheAndRedirect installs the optional gossip cache advertisement and
// load-redirect policy after P2P bootstrap (#1466, #1451).
func (rt *daemonRuntime) wireCacheAndRedirect(loadSampler func() p2p.PeerLoad) {
	if rt.cfg.Cache.Enabled && rt.gossip != nil {
		if cp, ok := rt.store.(interface{ ReadCacheHashes(int) []string }); ok {
			rt.gossip.SetCacheProvider(func() []string { return cp.ReadCacheHashes(p2p.CacheAdvertisementMaxHashes) })
		}
	}
	if !rt.cfg.LoadRedirect.Enabled || rt.rebuildSrc == nil || rt.gossip == nil || loadSampler == nil {
		return
	}
	policy := newLoadRedirectPolicy(rt.cfg.LoadRedirect, loadRedirectDeps{
		self: rt.serverId, cmap: rt.cmap, rf: rt.cfg.Global.ReplicationFactor,
		localLoad: loadSampler, peerLoad: rt.gossip.PeerLoad, peerAlive: rt.gossip.PeerAlive,
		peerCache: rt.gossip.PeerCache,
		metrics:   rt.metrics, nodes: len(rt.daemons),
	})
	rt.rebuildSrc.SetRedirectPolicy(policy)
	rt.metrics.SetLoadRedirectStatus(policy.Status)
}

// acceptLoop accepts connections and hands each to a goroutine.
func (rt *daemonRuntime) acceptLoop(ctx context.Context) error {
	for {
		connection, err := rt.server.Accept()
		if err != nil {
			if rt.selfDrained.Load() {
				return nil // auto-drain completed: listener intentionally closed
			}
			select {
			case <-ctx.Done():
				return nil // Shutting down gracefully
			default:
				log.Printf("Error accepting connection: %v", err)
				// 🛡️ Sentinel: Sleep briefly to prevent tight loop on transient errors (like EMFILE)
				// and avoid DoS via os.Exit(1).
				time.Sleep(10 * time.Millisecond)
				continue
			}
		}

		// Acquire slot before spinning up a new goroutine; if the slot
		// cannot be acquired because the server is shutting down or under heavy pressure,
		// close the accepted connection before returning (resource-leak prevention).
		if !rt.concurrency.AcquireSlot(ctx) {
			_ = connection.Close()
			return syscall.ECANCELED
		}
		rt.handlersWG.Add(1)
		go func(comm transport.Communicator) {
			defer rt.handlersWG.Done()
			defer rt.concurrency.ReleaseSlot()
			defer rt.recoverConnection(comm)
			rt.serveConnection(comm)
		}(connection)
	}
}

// recoverConnection is the per-connection panic guard (Rule 37/43).
func (rt *daemonRuntime) recoverConnection(comm transport.Communicator) {
	if r := recover(); r != nil {
		log.Printf("CRITICAL: Panic recovered in Daemon for %s: %v", comm.RemoteAddr(), r)
		_ = comm.Close()
		rt.metrics.IncErrors()
	}
}

// serveConnection runs one accepted connection. Admission failures return
// before the ACK/close defer, matching the original control flow.
// ingestRequest carries the validated fields of one object write.
type ingestRequest struct {
	remoteAddr  string
	fileName    string
	storageKey  string
	remotePath  string
	meta        common.FileMetadata
	mode        int
	finalTs     int64
	uploadStart time.Time
}

func (rt *daemonRuntime) serveConnection(comm transport.Communicator) {
	mc := rt.metrics
	mc.IncConnections()
	defer mc.DecConnections()

	// R5 phase 4: capture upload-start time only when latency histograms
	// are armed (zero cost otherwise).
	var uploadStart time.Time
	if mc.HistogramsEnabled() {
		uploadStart = time.Now()
	}

	remoteAddr := common.SanitizeLog(comm.RemoteAddr().String())
	authLimiter := common.NewAuthLimiter(time.Duration(rt.cfg.Global.AuthBackoffDelay) * time.Millisecond)

	// 🛡️ Zero-Crash: Log a warning if the cluster cannot meet the desired durability goal.
	if rt.cfg.Global.ReplicationFactor > len(rt.daemons) {
		log.Printf("⚠️ WARNING: Desired replication factor (%d) exceeds available node count (%d). Data will be stored in DEGRADED mode.", rt.cfg.Global.ReplicationFactor, len(rt.daemons))
	}

	// ⚡ Bolt: Hoist constant AuthToken padding and conversion out of the loop.
	expectedAuthToken := []byte(common.PadString(rt.cfg.Global.AuthToken, common.AuthTokenLength))

	// 🛡️ Sentinel: Adaptive failed-auth backoff & temporary lockout (issue #821).
	// When enabled, reject a source that is under backoff/lockout BEFORE any
	// crypto/network work to meter online brute-force attempts.
	if authLimiter.Enabled() && !authLimiter.Allow(remoteAddr) {
		log.Printf("AUTH: rejected connection from rate-limited source %s", remoteAddr)
		mc.IncErrors()
		return
	}

	rt.configureCommunicator(comm)

	// 🛡️ Sentinel: Apply a strict absolute deadline for the handshake phase to prevent Slowloris trickle attacks.
	if !beginPhase(comm, remoteAddr, "handshake", handshakeTimeout(rt.cfg)) {
		mc.IncErrors()
		return
	}

	success := false
	defer func() { rt.finishConnection(comm, remoteAddr, success) }()

	mode, finalTs, ok := rt.authenticate(comm, remoteAddr, authLimiter, expectedAuthToken)
	if !ok {
		return
	}

	meta, storageKey, remotePath, fileName, ok := rt.readMetadata(comm, remoteAddr)
	if !ok {
		return
	}

	success = rt.ingest(comm, ingestRequest{
		remoteAddr: remoteAddr, fileName: fileName, storageKey: storageKey,
		remotePath: remotePath, meta: meta, mode: mode, finalTs: finalTs, uploadStart: uploadStart,
	})
}

// finishConnection sends the success ACK (when the handler succeeded) and
// always closes the connection.
func (rt *daemonRuntime) finishConnection(comm transport.Communicator, remoteAddr string, success bool) {
	if success {
		log.Printf("AUDIT: Server ACK to Client %s => ACK%d", remoteAddr, rt.serverId)
		if err := comm.SendACK(rt.serverId); err != nil {
			log.Printf("ERROR: Failed to send ACK to client %s: %v", remoteAddr, err)
		}
	}
	_ = comm.Close()
}

// configureCommunicator injects the optional capabilities a protocol
// implementation may support (S3, P2P, OPRF).
func (rt *daemonRuntime) configureCommunicator(comm transport.Communicator) {
	// Inject storage store if the communicator supports it (e.g. S3 for list/delete)
	if s3Comm, ok := comm.(interface{ SetStore(storage.Store) }); ok {
		s3Comm.SetStore(rt.store)
	}
	if limComm, ok := comm.(interface{ SetMaxObjectSize(int64) }); ok {
		limComm.SetMaxObjectSize(common.ResolveObjectLimits(rt.cfg.Storage.MaxObjectSize).MaxObject)
	}
	// Inject the configured S3 bucket name for bucket-management operations
	if bcComm, ok := comm.(interface{ SetConfiguredBucket(string) }); ok {
		bcComm.SetConfiguredBucket(rt.cfg.Storage.S3Bucket)
	}
	if ns, ok := rt.store.(interface{ SetNotificationAllowPrivateEndpoints(bool) }); ok {
		ns.SetNotificationAllowPrivateEndpoints(rt.cfg.S3.NotificationAllowPrivateEndpoints)
	}
	// R10 Phase 3 (#938): propagate the webhook retry budget so gateway-
	// dispatched events (multipart completion, delete) use the configured bound.
	if nrComm, ok := comm.(interface{ SetNotificationRetryMax(int) }); ok {
		nrComm.SetNotificationRetryMax(rt.cfg.S3.NotificationRetryMax)
	}
	// Inject dedicated S3 gateway SigV4 credentials (issue #656). When
	// configured, inbound SigV4 requests must present these access/secret
	// keys instead of the momo auth token.
	if scComm, ok := comm.(interface{ SetSigV4GatewayCredentials(string, string) }); ok {
		scComm.SetSigV4GatewayCredentials(rt.cfg.Storage.S3ServerAccessKey, rt.cfg.Storage.S3ServerSecretKey)
	}
	// Inject metrics hook for download/delete/error instrumentation
	if mhComm, ok := comm.(interface{ SetMetricsHook(transport.MetricsHook) }); ok {
		mhComm.SetMetricsHook(rt.metrics)
	}
	// #1474: only trusted native communicators receive the PrimarySplay
	// feedback sink; external S3 clients cannot inject scores.
	if fbComm, ok := comm.(interface {
		SetUploadFeedbackSink(transport.UploadFeedbackSink)
	}); ok && !comm.IsExternalClient() {
		fbComm.SetUploadFeedbackSink(rt)
	}
	rt.configureCluster(comm)
}

// configureCluster injects scatter-gather, lease, and OPRF capabilities when
// those cluster services are enabled.
func (rt *daemonRuntime) configureCluster(comm transport.Communicator) {
	// Inject scatter-gather and lease capabilities if P2P is enabled
	if rt.scatterGather != nil {
		if glComm, ok := comm.(interface{ SetGlobalLister(transport.GlobalLister) }); ok {
			lister := NewScatterGatherLister(rt.scatterGather, rt.store,
				time.Duration(rt.cfg.P2P.ScatterGatherTimeout)*time.Second)
			lister.SetMaxObjectSize(common.ResolveObjectLimits(rt.cfg.Storage.MaxObjectSize).MaxObject)
			glComm.SetGlobalLister(lister)
		}
		if dpComm, ok := comm.(interface {
			SetDeletePropagator(transport.DeletePropagator)
		}); ok {
			dpComm.SetDeletePropagator(NewScatterGatherDeleter(rt.scatterGather,
				time.Duration(rt.cfg.P2P.ScatterGatherTimeout)*time.Second))
		}
	}
	if rt.leaseManager != nil {
		if laComm, ok := comm.(interface{ SetLeaseAcquirer(transport.LeaseAcquirer) }); ok {
			laComm.SetLeaseAcquirer(NewLeaseAcquirerAdapter(rt.leaseManager))
		}
		// #1636: the S3 delete lease honors [p2p] lease_timeout; the native
		// path keeps its caller-supplied operation timeout (#666).
		if ltComm, ok := comm.(interface{ SetDeleteLeaseTimeout(time.Duration) }); ok {
			ltComm.SetDeleteLeaseTimeout(time.Duration(rt.cfg.P2P.LeaseTimeout) * time.Second)
		}
	}
	if rt.oprfService != nil {
		if opComm, ok := comm.(interface{ SetOPRFService(transport.OPRFService) }); ok {
			opComm.SetOPRFService(rt.oprfService)
		}
	}
}

// authenticate performs the handshake, resolves the transaction mode, echoes
// it, and extends the deadline for metadata.
func (rt *daemonRuntime) authenticate(comm transport.Communicator, remoteAddr string, authLimiter *common.AuthLimiter, expectedAuthToken []byte) (mode int, finalTs int64, ok bool) {
	mode, ts, err := comm.HandshakeServer(expectedAuthToken)
	if err != nil {
		if err == transport.ErrRequestHandled {
			// The request was completely handled by the gateway layer (e.g., list, get, delete)
			return 0, 0, false
		}
		log.Printf("AUDIT: Handshake failed from %s: %v", remoteAddr, common.SanitizeLog(err.Error()))
		rt.metrics.IncErrors()
		// 🛡️ Sentinel: record the failure for adaptive backoff (issue #821).
		if authLimiter.Enabled() {
			authLimiter.RecordFailure(remoteAddr)
		}
		return 0, 0, false
	}

	// 🛡️ Sentinel: Add audit logging for successful authentication
	log.Printf("AUDIT: Successful authentication from %s", remoteAddr)
	// 🛡️ Sentinel: successful auth releases any backoff/lockout (issue #821).
	if authLimiter.Enabled() {
		authLimiter.RecordSuccess(remoteAddr)
	}

	mode, finalTs = rt.resolveMode(comm, mode, ts)
	log.Printf("Cluster object global timestamp: %d", finalTs)
	log.Printf("Server Daemon replicationMode: %d", mode)

	// Send the selected replication mode back to the client
	if err := comm.SendReplicationMode(mode); err != nil {
		log.Printf("AUDIT: Error sending replication mode to %s: %v", remoteAddr, common.SanitizeLog(err.Error()))
		rt.metrics.IncErrors()
		return 0, 0, false
	}

	// 🛡️ Sentinel: Extend the absolute deadline to allow the client time to establish
	// splay connections and pre-compute file hashes before sending metadata.
	if !beginPhase(comm, remoteAddr, "metadata", metadataDeadline(rt.cfg)) {
		rt.metrics.IncErrors()
		return 0, 0, false
	}
	return mode, finalTs, true
}

// resolveMode picks the transaction's replication mode from the peer/client
// role, bounds it, and downgrades client-side modes for external clients.
func (rt *daemonRuntime) resolveMode(comm transport.Communicator, replicationMode int, ts int64) (int, int64) {
	// 🛡️ CVE-007: Use cryptographic peer authentication (IsPeer) instead of the
	// insecure DummyEpoch timestamp check.
	repState := rt.state.snapshot()
	var finalTs int64
	if !comm.IsPeer() {
		// We are the Primary for this transaction (direct client connection).
		finalTs = time.Now().UnixNano()
		replicationMode = repState.New
		log.Printf("AUDIT: Node %d acting as Primary (Client connected)", rt.serverId)
	} else {
		// We are a Secondary (this is a forwarded connection from another node).
		finalTs = ts
		log.Printf("AUDIT: Node %d acting as Secondary (Primary requested mode %d)", rt.serverId, replicationMode)
	}

	// 🛡️ Sentinel: Ensure the replicationMode is within valid bounds.
	if replicationMode == 0 {
		replicationMode = common.ReplicationNone
	}

	// Downgrade client-side replication modes for external S3 clients.
	if comm.IsExternalClient() {
		replicationMode = rt.downgradeExternalMode(replicationMode)
	}
	return replicationMode, finalTs
}

// downgradeExternalMode walks the configured order to the next server-side
// mode when an external client cannot drive client-side replication.
func (rt *daemonRuntime) downgradeExternalMode(replicationMode int) int {
	order := rt.cfg.Global.ReplicationOrder
	if rt.cfg.ReplicationOrder.Enabled {
		if dynamic, ok := replication_order.ActiveOrder(); ok {
			order = dynamic
		}
	}
	for _, csm := range rt.cfg.Global.ClientSideReplicationModes {
		if replicationMode != csm {
			continue
		}
		originalMode := replicationMode
		replicationMode = downgradeToServerSideMode(replicationMode, order, rt.cfg.Global.ClientSideReplicationModes)
		log.Printf("AUDIT: External client detected — downgraded replication mode %d → %d (per-transaction, global state unchanged)", originalMode, replicationMode)
		break
	}
	return replicationMode
}

// readMetadata receives and validates the object metadata.
func (rt *daemonRuntime) readMetadata(comm transport.Communicator, remoteAddr string) (meta common.FileMetadata, storageKey, remotePath, fileName string, ok bool) {
	meta, err := comm.ReceiveMetadata()
	if err != nil {
		log.Printf("AUDIT: Error getting metadata from %s: %v", remoteAddr, common.SanitizeLog(err.Error()))
		rt.metrics.IncErrors()
		_ = comm.Close()
		return meta, "", "", "", false
	}

	// 🛡️ Sentinel: Sanitize Hash immediately to prevent path traversal in all downstream consumers.
	if meta.Hash == "" || strings.Contains(meta.Hash, ".") || strings.Contains(meta.Hash, "/") || strings.Contains(meta.Hash, "\\") {
		log.Printf("AUDIT: Invalid hash received from %s: %v", common.SanitizeLog(remoteAddr), common.SanitizeLog(meta.Hash))
		// ⚡ Bolt: Map to syscall.EBADMSG for POSIX compliance.
		rt.metrics.IncErrors()
		return meta, "", "", "", false
	}

	// 🛡️ Sentinel: Sanitize and normalize fileName to prevent path traversal attacks (Rule 4).
	rawFileName := meta.Name
	if rawFileName == "" {
		log.Printf("AUDIT: Invalid filename received from %s: empty", remoteAddr)
		rt.metrics.IncErrors()
		return meta, "", "", "", false
	}
	if err := common.ValidatePath(rawFileName); err != nil {
		log.Printf("AUDIT: Invalid filename received from %s: %v", common.SanitizeLog(remoteAddr), common.SanitizeLog(rawFileName))
		rt.metrics.IncErrors()
		return meta, "", "", "", false
	}
	fileName = filepath.Base(rawFileName)
	if strings.Contains(rawFileName, "/") {
		remotePath = filepath.Dir(rawFileName)
	}
	storageKey = rawFileName

	// 🛡️ Sentinel: Enforce maximum file size to prevent Denial of Service via resource exhaustion
	maxObject := common.ResolveObjectLimits(rt.cfg.Storage.MaxObjectSize).MaxObject
	if meta.Size < 0 || meta.Size > maxObject {
		log.Printf("AUDIT: Invalid file size received from %s: %d (max: %d)", remoteAddr, meta.Size, maxObject)
		// ⚡ Bolt: Map to syscall.EBADMSG for POSIX compliance.
		rt.metrics.IncErrors()
		return meta, "", "", "", false
	}

	// 🛡️ Zero-Crash: Defensive check for storage initialization.
	if rt.store == nil {
		log.Printf("AUDIT: Storage error for %s: store not initialized: %v", remoteAddr, syscall.EIO)
		rt.metrics.IncErrors()
		return meta, "", "", "", false
	}
	return meta, storageKey, remotePath, fileName, true
}

// announceMetadataStatus decides whether the payload can be skipped (dedup)
// and tells the client which status to use.
func (rt *daemonRuntime) announceMetadataStatus(comm transport.Communicator, remoteAddr string, meta common.FileMetadata, storageKey string) (canDedup bool, ok bool) {
	if rt.placementMismatch.Load() {
		log.Printf("AUDIT: refusing new write from %s: placement fingerprint mismatch", remoteAddr)
		rt.metrics.IncErrors()
		return false, false
	}
	if rt.autoDrain != nil && rt.autoDrain.Draining() {
		log.Printf("AUDIT: rejecting new write from %s while self-draining", remoteAddr)
		rt.metrics.IncErrors()
		return false, false
	}
	// ⚡ Bolt: Content-Addressable Deduplication Check.
	exists, err := rt.store.Has(meta.Hash)
	if err != nil {
		log.Printf("AUDIT: Storage error checking hash %s: %v", common.SanitizeLog(meta.Hash), common.SanitizeLog(err.Error()))
		rt.metrics.IncErrors()
		return false, false
	}

	// 🛡️ CVE-005: Prevent deduplication confusion attack.
	// Only skip payload if the name already maps to the same hash (legitimate re-upload).
	if exists {
		existingHash, hashErr := rt.store.GetHashForName(storageKey)
		if hashErr == nil && existingHash == meta.Hash {
			canDedup = true
		}
	}

	status := transport.MetadataStatusSendPayload
	if canDedup {
		// ⚡ Bolt: Deduplication hit. Just update metadata mapping without reading payload.
		log.Printf("AUDIT: Deduplication hit for %s (hash: %s)", common.SanitizeLog(remoteAddr), common.SanitizeLog(meta.Hash))
		rt.metrics.IncDedupHits()
		status = transport.MetadataStatusSkipPayload
	}
	if err := comm.SendMetadataStatus(status); err != nil {
		log.Printf("AUDIT: Error sending metadata status to %s: %v", remoteAddr, common.SanitizeLog(err.Error()))
		rt.metrics.IncErrors()
		return false, false
	}
	return canDedup, true
}

// ingest stores the object and drives the configured replication strategy.
func (rt *daemonRuntime) ingest(comm transport.Communicator, req ingestRequest) bool {
	remoteAddr, fileName, storageKey := req.remoteAddr, req.fileName, req.storageKey
	meta, mode, finalTs := req.meta, req.mode, req.finalTs
	mode = rt.ingestMode(comm, mode, meta.Size)
	canDedup, ok := rt.announceMetadataStatus(comm, remoteAddr, meta, storageKey)
	if !ok {
		return false
	}

	// Calculate Placement using CRUSH
	factor := rt.cfg.Global.ReplicationFactor
	if mode == common.ReplicationNone {
		factor = 1
	}
	placement, err := rt.cmap.Placement(meta.Hash, factor)
	if err != nil {
		log.Printf("AUDIT: Placement failed for %s: %v", common.SanitizeLog(meta.Hash), common.SanitizeLog(err.Error()))
		rt.metrics.IncErrors()
		return false
	}

	// 🛡️ Sentinel: Apply an absolute deadline based on file size.
	absoluteDeadline := time.Now().Add(5*time.Minute + time.Duration(meta.Size/(10*1024*1024))*time.Minute)
	_ = comm.SetAbsoluteDeadline(absoluteDeadline)

	job := &replicationJob{
		rt: rt, comm: comm, remoteAddr: remoteAddr, fileName: fileName,
		storageKey: storageKey, remotePath: req.remotePath, meta: meta,
		mode: mode, finalTs: finalTs, factor: factor, canDedup: canDedup,
		tracker: &forwardTracker{timeout: replicationForwardDeadline(rt.cfg, meta.Size)},
	}

	var handled bool
	// Handle the file based on the replication mode.
	// ReplicationPrimarySplay is intentionally grouped with ReplicationNone:
	// replication is driven by the momo client, so the receiving server stores
	// locally without forwarding.
	switch mode {
	case common.ReplicationNone, common.ReplicationPrimarySplay:
		handled = job.storeLocally()
	case common.ReplicationChain:
		handled = job.chain(placement)
	case common.ReplicationSplay:
		handled = job.splay(placement)
	default:
		log.Printf("AUDIT: *** ERROR: Unknown replication type from %s", remoteAddr)
		rt.metrics.IncErrors()
		handled = false
	}
	if !handled {
		return false
	}
	return job.finalize(req.uploadStart)
}

// ingestMode applies contextual size routing only to primary uploads. Peer
// forwards keep the mode negotiated by the primary so secondary Chain hops
// cannot flip to Splay and silently drop replicas (#1483).
func (rt *daemonRuntime) ingestMode(comm transport.Communicator, mode int, size int64) int {
	if comm == nil || comm.IsPeer() {
		return mode
	}
	return rt.contextualMode(mode, size)
}

// contextualMode applies configured size buckets to server-coordinated
// uploads: Chain/Splay are chosen from OrderForSize(meta.Size). Client-driven
// modes and configurations without buckets keep the negotiated mode (#1480).
func (rt *daemonRuntime) contextualMode(mode int, size int64) int {
	if !rt.cfg.ReplicationOrder.Enabled || len(rt.cfg.ReplicationOrder.SizeBuckets) == 0 {
		return mode
	}
	if mode == common.ReplicationPrimarySplay {
		rt.sizeBucketWarnOnce.Do(func() {
			log.Printf("AUDIT: [replication_order] size_buckets ignored for client-driven PrimarySplay uploads (#1482); buckets apply only to Chain/Splay")
		})
		return mode
	}
	if mode != common.ReplicationChain && mode != common.ReplicationSplay {
		return mode
	}
	for _, candidate := range replication_order.OrderForSize(size) {
		if candidate == common.ReplicationChain || candidate == common.ReplicationSplay {
			return candidate
		}
	}
	return mode
}

// replicationJob carries one accepted object through local storage and the
// per-mode forwarding path.
type replicationJob struct {
	rt         *daemonRuntime
	comm       transport.Communicator
	remoteAddr string
	fileName   string
	storageKey string
	remotePath string
	meta       common.FileMetadata
	mode       int
	finalTs    int64
	factor     int
	canDedup   bool
	tracker    *forwardTracker
}

// storeLocally writes the object (metadata only on a dedup hit) and applies the
// S3-surface side effects.
func (j *replicationJob) storeLocally() bool {
	var applied bool
	if j.canDedup {
		// ⚡ Bolt: Deduplication hit. Just update metadata mapping without reading payload.
		var err error
		applied, err = putWithTimestamp(j.rt.store, j.storageKey, j.meta.Hash, j.meta.Size, j.remotePath, nil, j.finalTs)
		if err != nil {
			log.Printf("AUDIT: Error updating metadata for %s from %s: %v", common.SanitizeLog(j.fileName), common.SanitizeLog(j.remoteAddr), common.SanitizeLog(err.Error()))
			j.rt.metrics.IncErrors()
			return false
		}
	} else {
		var err error
		applied, err = getFileWithTimestamp(j.comm, j.rt.store, j.storageKey, j.meta.Hash, j.meta.Size, j.remotePath, j.finalTs)
		if err != nil {
			log.Printf("AUDIT: Error getting file from %s: %v", j.remoteAddr, common.SanitizeLog(err.Error()))
			j.rt.metrics.IncErrors()
			return false
		}
	}
	if !applied {
		log.Printf("AUDIT: Ignored stale overwrite for %s from %s (finalTs=%d)", common.SanitizeLog(j.storageKey), common.SanitizeLog(j.remoteAddr), j.finalTs)
		return true
	}
	persistS3Meta(j.rt.store, j.storageKey, j.meta)
	afterS3ObjectWrite(j.comm, j.rt.store, j.storageKey, j.meta.Hash, j.meta.Size, j.rt.cfg.S3.NotificationRetryMax)
	return true
}

// chain stores locally, forwards to the next placement member, and waits.
func (j *replicationJob) chain(placement []*common.Node) bool {
	myPos := -1
	for i, n := range placement {
		if n.ID == j.rt.serverId {
			myPos = i
			break
		}
	}

	j.tracker.add(1)
	if !j.storeLocally() {
		j.tracker.done()
		return false
	}
	if myPos != -1 && myPos < len(placement)-1 {
		nextHop := placement[myPos+1]
		log.Printf("AUDIT: Chain forwarding from Node %d to Node %d", j.rt.serverId, nextHop.ID)
		go (&peerReplicator{job: j}).forwardAsync(nextHop.ID, "Chain")
	} else {
		j.tracker.done()
	}
	j.tracker.wait(j.rt.metrics, j.fileName)
	return true
}

// splay stores locally and forwards to every other placement member when this
// node drives replication, otherwise stores locally only.
func (j *replicationJob) splay(placement []*common.Node) bool {
	if len(placement) == 0 || (placement[0].ID != j.rt.serverId && !j.comm.IsExternalClient()) {
		// We are a secondary in a splay, just receive the file if needed.
		return j.storeLocally()
	}

	// Forward to every placement member except this node. When self is the
	// primary this is placement[1:]; an external client that landed on a
	// non-primary member still replicates to the rest of the set (issue #647).
	targets := make([]int, 0, len(placement)-1)
	for _, n := range placement {
		if n.ID != j.rt.serverId {
			targets = append(targets, n.ID)
		}
	}
	j.tracker.add(len(targets))
	if !j.storeLocally() {
		j.tracker.doneN(len(targets))
		return false
	}
	pr := &peerReplicator{job: j}
	for _, id := range targets {
		go pr.forwardAsync(id, "Splay")
	}
	j.tracker.wait(j.rt.metrics, j.fileName)
	return true
}

// finalize applies the forwarding-failure and write-quorum gates, then records
// success metrics.
func (j *replicationJob) finalize(uploadStart time.Time) (ok bool) {
	defer j.recordFinalObservation(uploadStart, &ok)
	if j.tracker.failedNow() {
		log.Printf("AUDIT: Upload from %s stored locally but replication forwarding failed", j.remoteAddr)
		j.rt.metrics.IncErrors()
		return false
	}

	// R3-C2 (#1323): enforce write_quorum. The local store is one
	// acknowledged replica; each successful forwarder waited for its
	// peer's ACK, so it is another. Suppressing success withholds the
	// ACK, which surfaces to the client as a failed write instead of a
	// durability promise we did not keep.
	acks := 1 + int(j.tracker.acks.Load())
	if q := j.rt.cfg.Global.WriteQuorum; q > 1 && acks < q {
		log.Printf("AUDIT: Upload from %s reached %d replica(s) but write_quorum requires %d; withholding ACK", j.remoteAddr, acks, q)
		j.rt.metrics.IncErrors()
		j.rt.metrics.IncReplicationFailures()
		return false
	}

	j.rt.metrics.IncUploads()
	if !j.canDedup {
		j.rt.metrics.AddBytesUploaded(uint64(j.meta.Size))
	}
	if !uploadStart.IsZero() {
		j.rt.metrics.RecordRequestLatency("upload", time.Since(uploadStart))
	}
	return true
}

// recordFinalObservation records one primary-upload data-path sample when the
// job succeeded or failed. Peer hops are skipped (#1483).
func (j *replicationJob) recordFinalObservation(uploadStart time.Time, ok *bool) {
	if j == nil || j.rt == nil || ok == nil {
		return
	}
	if j.comm != nil && j.comm.IsPeer() {
		return
	}
	var latencyNs int64
	if !uploadStart.IsZero() {
		latencyNs = time.Since(uploadStart).Nanoseconds()
		if latencyNs < 0 {
			latencyNs = 0
		}
	}
	var bytes int64
	if !j.canDedup {
		bytes = j.meta.Size
	}
	j.rt.observeDataPath(j.mode, replication_order.ModeResult{Success: *ok, LatencyNs: latencyNs, Bytes: bytes, SizeBytes: bytes})
}

// forwardTracker coordinates forwarding goroutines, their durable ACKs, and a
// bounded wait so an unresponsive peer cannot block the handler forever.
type forwardTracker struct {
	wg      sync.WaitGroup
	mu      sync.Mutex
	failed  bool
	acks    atomic.Int32
	timeout time.Duration
}

func (t *forwardTracker) add(n int) { t.wg.Add(n) }
func (t *forwardTracker) done()     { t.wg.Done() }
func (t *forwardTracker) doneN(n int) {
	for i := 0; i < n; i++ {
		t.wg.Done()
	}
}
func (t *forwardTracker) fail() {
	t.mu.Lock()
	t.failed = true
	t.mu.Unlock()
}
func (t *forwardTracker) ack() { t.acks.Add(1) }
func (t *forwardTracker) failedNow() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.failed
}

// wait blocks until the forwarders finish or the forwarding deadline fires.
func (t *forwardTracker) wait(mc *MetricsCollector, fileName string) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		t.wg.Wait()
	}()
	deadline := t.timeout
	if deadline <= 0 {
		deadline = forwardTimeout()
	}
	select {
	case <-done:
		// all forwarders completed
	case <-time.After(deadline):
		log.Printf("AUDIT: Replication forwarding timed out after %v for %s", deadline, common.SanitizeLog(fileName))
		mc.IncErrors()
		t.fail()
	}
}

// peerReplicator forwards one stored blob to one peer and counts a durable ACK.
type peerReplicator struct {
	job *replicationJob
}

// replicate streams the local blob to a peer and waits for its ACK.
func (pr *peerReplicator) replicate(id int) (err error) {
	defer common.RecoverErr("replicateToPeer", &err)
	j := pr.job
	reader, _, getErr := j.rt.store.Get(j.storageKey)
	if getErr != nil {
		return fmt.Errorf("read blob for forwarding: %w", getErr)
	}
	defer func() { _ = reader.Close() }()

	// R5 phase 4: time replication only when histograms are armed.
	var replStart time.Time
	if j.rt.metrics.HistogramsEnabled() {
		replStart = time.Now()
	}
	if fwdErr := forwardStream()(j.rt.cfg, reader, client.StreamOptions{Name: j.storageKey, Hash: j.meta.Hash, Size: j.meta.Size, S3Headers: getS3Meta(j.rt.store, j.storageKey), ServerID: id, Timestamp: j.finalTs, RequestedMode: j.mode, ReplicationFactor: j.factor}); fwdErr != nil {
		return fwdErr
	}
	j.rt.metrics.AddBytesReplicated(uint64(j.meta.Size))
	j.tracker.ack()
	if !replStart.IsZero() {
		j.rt.metrics.RecordReplicationLatency(time.Since(replStart))
	}
	return nil
}

// forwardAsync is the goroutine body: send, then record failure or completion.
func (pr *peerReplicator) forwardAsync(id int, label string) {
	defer pr.job.tracker.done()
	if err := pr.replicate(id); err != nil {
		log.Printf("AUDIT: %s forwarding to node %d failed: %v", label, id, common.SanitizeLog(err.Error()))
		pr.job.rt.metrics.IncErrors()
		pr.job.rt.metrics.IncReplicationFailures()
		pr.job.tracker.fail()
	}
}
