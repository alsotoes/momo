// Package server provides the core functionality for the momo server.
package server

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"go.etcd.io/bbolt"

	"github.com/alsotoes/momo/src/client"
	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/p2p"
	"github.com/alsotoes/momo/src/storage"
	"github.com/alsotoes/momo/src/transport"
)

// connectToPeer is an alias for the client.Connect function, used to connect to other servers in the cluster for data replication.
var connectToPeer = client.Connect

// forwardStreamFunc is the signature of client.ConnectStream, used for streaming
// replication forwarding from a store reader instead of a local file path.
// It is a named type so tests may swap it atomically without racing concurrent
// connection-handler goroutines (issue #628).
type forwardStreamFunc func(cfg common.Configuration, content io.Reader, name, hash string, size int64, remotePath string, s3Headers map[string]string, serverId int, timestamp int64, requestedMode int, replicationFactor int) error

// connectToPeerStream is an atomic pointer to client.ConnectStream. It is atomic
// so tests may override the forwarder without a data race against the daemon's
// concurrent forwarding goroutines.
var connectToPeerStream atomic.Pointer[forwardStreamFunc]

// replicationForwardTimeout bounds how long the server waits for replication
// forwarding goroutines to complete before abandoning them. Without this bound,
// a hung peer or stalled backing store would block the connection-handler
// goroutine indefinitely (issue #628). It is atomic so tests may shorten the
// window without a data race against concurrent connection handlers.
var replicationForwardTimeout atomic.Int64

func init() {
	replicationForwardTimeout.Store(int64(30 * time.Second))
	fwd := forwardStreamFunc(client.ConnectStream)
	connectToPeerStream.Store(&fwd)
}

// forwardTimeout returns the current replication forwarding wait deadline.
func forwardTimeout() time.Duration {
	return time.Duration(replicationForwardTimeout.Load())
}

// forwardStream returns the current connectToPeerStream implementation.
func forwardStream() forwardStreamFunc {
	return *connectToPeerStream.Load()
}

// Daemon is the core of the momo server.
// It listens for incoming connections and handles file uploads and replication.
// The server's behavior is determined by the replicationMode, which is received from the client.
//
// The server can operate in one of the following replication modes:
//   - ReplicationNone: The server saves the file without replicating it to other nodes.
//   - ReplicationSplay: The primary server replicates the file to all other servers in the cluster.
//   - ReplicationChain: Servers are arranged in a chain. The primary server replicates to the next server in the chain, which then replicates to the next, and so on.
//   - ReplicationPrimarySplay: Client-side replication. The momo client fans the
//     upload out to replication_factor nodes (CRUSH placement) concurrently
//     (client.go:226); the receiving server just stores locally and must NOT
//     forward, so this mode shares the ReplicationNone store path. For external
//     S3 clients, which cannot perform client-side fan-out, the server downgrades
//     the mode to the next server-side mode in replication_order
//     (client_side_replication_modes) per connection.
//
// The replication mode is determined by the client, and for secondary servers, it's influenced by the timestamp of the operation.
func Daemon(ctx context.Context, cfg common.Configuration, serverId int, state *ReplicationState) (err error) {
	defer common.RecoverErr("Daemon", &err)

	rt, err := newDaemonRuntime(ctx, cfg, serverId, state)
	if err != nil {
		return err
	}
	defer rt.Close()
	return rt.Run(ctx)
}

// persistS3Meta stores preserved S3 object metadata (Content-Type, x-amz-meta-*)
// at rest keyed by the storage key (issue #772). Uses an optional type assertion
// so stores that do not implement PutS3Meta simply skip persistence.
func persistS3Meta(store storage.Store, key string, meta common.FileMetadata) {
	if len(meta.S3Headers) == 0 {
		return
	}
	ps, ok := store.(interface {
		PutS3Meta(string, map[string]string) error
	})
	if !ok {
		return
	}
	if err := ps.PutS3Meta(key, meta.S3Headers); err != nil {
		log.Printf("AUDIT: Error persisting S3 metadata for %s: %v", key, common.SanitizeLog(err.Error()))
	}
}

// afterS3ObjectWrite applies the S3-surface side effects of a completed object
// write: version recording when the gateway's bucket is versioned, then
// notification delivery to matching webhook rules (R10, #938). Both are
// S3-surface concepts: native-protocol writes never version and never notify.
// Version records live in node-local metadata; cross-node version-chain
// replication is a tracked follow-up (see openspec/changes/r10-s3-breadth).
func afterS3ObjectWrite(comm transport.Communicator, store storage.Store, key, hash string, size int64, retryMax int) {
	if !comm.IsExternalClient() {
		return
	}
	afterS3ObjectWriteBucket(store, comm.ConfiguredBucket(), key, hash, size, retryMax)
}

// afterS3ObjectWriteBucket records a version (when the bucket is versioned) and
// dispatches an ObjectCreated notification for one bucket-scoped object write.
func afterS3ObjectWriteBucket(store storage.Store, bucket, key, hash string, size int64, retryMax int) {
	if bucket == "" {
		return // legacy flat namespace: no bucket to version or notify
	}

	versionID := ""
	if vs, ok := store.(transport.VersioningStore); ok {
		versioned, err := vs.IsVersioned(bucket)
		if err != nil {
			log.Printf("AUDIT: versioning check failed for %s: %v", bucket, common.SanitizeLog(err.Error()))
		} else if versioned {
			vid, rerr := vs.RecordVersion(bucket, key, hash, size)
			if rerr != nil {
				log.Printf("AUDIT: failed to record version for %s: %v", key, common.SanitizeLog(rerr.Error()))
			} else {
				versionID = vid
			}
		}
	}

	dispatchObjectEvent(store, bucket, key, versionID, storage.EventObjectCreatedPut, retryMax)
}

// dispatchObjectEvent delivers one S3 event to the bucket's notification rules.
// A store without notification support makes it inert. Delivery is synchronous
// and bounded by the rule's retry budget; failures are logged, never fatal.
func dispatchObjectEvent(store storage.Store, bucket, key, versionID string, eventType storage.EventType, retryMax int) {
	ns, ok := store.(interface {
		DispatchNotification(string, string, string, storage.EventType, time.Time, int) (storage.NotificationOutcome, error)
	})
	if !ok {
		return
	}
	if _, err := ns.DispatchNotification(bucket, key, versionID, eventType, time.Now(), retryMax); err != nil {
		log.Printf("AUDIT: notification dispatch failed for %s: %v", key, common.SanitizeLog(err.Error()))
	}
}

// getS3Meta reads preserved S3 object metadata at rest for replication
// forwarding. Uses an optional type assertion; returns nil when unsupported.
func getS3Meta(store storage.Store, key string) map[string]string {
	gs, ok := store.(interface {
		GetS3Meta(string) map[string]string
	})
	if !ok {
		return nil
	}
	return gs.GetS3Meta(key)
}

// buildP2PTLSConfig constructs a *tls.Config for the P2P transport from the
// configuration. Returns nil if TLS is not configured (caller should log a
// warning). The config uses mutual TLS authentication: the node presents its
// own certificate and verifies peers against the CA.
func buildP2PTLSConfig(cfg common.Configuration) (*tls.Config, error) {
	if cfg.P2P.TLSCertFile == "" && cfg.P2P.TLSKeyFile == "" {
		return nil, nil
	}
	if cfg.P2P.TLSCertFile == "" || cfg.P2P.TLSKeyFile == "" {
		return nil, fmt.Errorf("p2p tls_cert_file and tls_key_file must be configured together: %w", syscall.EINVAL)
	}

	cert, err := tls.LoadX509KeyPair(cfg.P2P.TLSCertFile, cfg.P2P.TLSKeyFile)
	if err != nil {
		return nil, fmt.Errorf("failed to load P2P TLS cert/key: %w", syscall.EINVAL)
	}

	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}

	if cfg.P2P.TLSCAFile != "" {
		caData, err := os.ReadFile(cfg.P2P.TLSCAFile)
		if err != nil {
			return nil, fmt.Errorf("failed to read P2P CA cert file: %w", syscall.EIO)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caData) {
			return nil, fmt.Errorf("failed to parse P2P CA cert file: %w", syscall.EINVAL)
		}
		tlsConfig.RootCAs = pool
		tlsConfig.ClientCAs = pool
		tlsConfig.ClientAuth = tls.RequireAndVerifyClientCert
	}

	return tlsConfig, nil
}

// bootstrapP2P starts the P2P transport and gossip protocol alongside the main daemon.
// It connects to all configured daemon peers as bootstrap seeds and begins
// exchanging heartbeats for dynamic membership discovery.
// Returns the ScatterGather and LeaseManager instances for use by the server.
// joinHandler logs joins and, when membership rebalancing is on, migrates the
// blobs the joining peer now owns.
func joinHandler(ctx context.Context, rb *rebalanceRunner) func(*p2p.Peer) {
	return func(peer *p2p.Peer) {
		log.Printf("P2P: peer %d joined cluster from %s", peer.ID, peer.Addr)
		if rb != nil {
			go rb.onPeerJoin(ctx, int(peer.ID))
		}
	}
}

// newJoinMigrator builds the runner used on peer join, or nil when membership
// rebalancing is off or unsafe (no CAS store, no rebuild source, degraded read
// disabled).
func newJoinMigrator(ctx context.Context, cfg common.Configuration, serverId int, store storage.Store, rebuildSrc *DaemonRebuildSource) *rebalanceRunner {
	if !cfg.Rebalance.Enabled || !cfg.Storage.DegradedRead || rebuildSrc == nil {
		return nil
	}
	cs, ok := store.(*storage.CASStore)
	if !ok {
		return nil
	}
	return &rebalanceRunner{store: cs, pusher: rebuildSrc, cmap: rebuildSrc.cmap, self: serverId, rf: cfg.Global.ReplicationFactor, cfg: cfg.Rebalance}
}

// newCoordinationHealthMonitor maps the configuration onto a health monitor, or
// returns nil when proactive handoff is disabled.
func newCoordinationHealthMonitor(cfg common.ConfigurationCoordinationFailover, lm *p2p.LeaseManager) *p2p.HealthMonitor {
	if !cfg.Enabled {
		return nil
	}
	return p2p.NewHealthMonitor(p2p.HealthMonitorConfig{
		Interval: time.Duration(cfg.Interval) * time.Second,
		Cooldown: time.Duration(cfg.Cooldown) * time.Second,
		Limits: p2p.HealthLimits{
			CPUPercent:    cfg.CPUThreshold,
			MemPercent:    cfg.MemoryThreshold,
			Goroutines:    cfg.GoroutineThreshold,
			MinGoroutines: 8,
		},
	}, nil, lm)
}

// newLoadSampler builds the gossip load publisher: disk utilisation from the
// storage backend and in-flight requests from the metrics collector. The
// replication queue is not tracked per node yet, so it reports zero.
func newLoadSampler(store storage.Store, metrics *MetricsCollector) func() p2p.PeerLoad {
	return func() p2p.PeerLoad {
		var pct uint8
		if du, ok := store.(interface {
			GetDiskUsage() (uint64, uint64, error)
		}); ok {
			if used, free, err := du.GetDiskUsage(); err == nil {
				if total := used + free; total > 0 {
					pct = uint8(used * 100 / total)
				}
			}
		}
		if cs, ok := store.(*storage.CASStore); ok {
			if q := cs.RecoveryQoS(); q != nil {
				q.ObserveForeground(metrics.AverageRequestLatencyMs(), float64(pct))
			}
		}
		return p2p.PeerLoad{
			DiskUsedPercent:  pct,
			InflightRequests: metrics.ActiveConnections(),
			UpdatedUnixNano:  time.Now().UnixNano(),
		}
	}
}

// resolveGossipAddr derives this node's gossip listen address from its host and
// the configured base gossip port.
func resolveGossipAddr(cfg common.Configuration, serverId int, daemons []*common.Daemon) string {
	host, _, err := net.SplitHostPort(daemons[serverId].Host)
	if err != nil {
		host = "0.0.0.0"
	}
	return net.JoinHostPort(host, strconv.Itoa(gossipBasePort(cfg)+serverId))
}

// gossipBasePort returns the configured base gossip port (default 4450).
func gossipBasePort(cfg common.Configuration) int {
	basePort, err := strconv.Atoi(cfg.P2P.GossipPort)
	if err != nil {
		return 4450
	}
	return basePort
}

// startP2PTransport builds and listens on the gossip transport.
func startP2PTransport(cfg common.Configuration, serverId int, daemons []*common.Daemon, gossipAddr string) (*p2p.TCPTransport, bool) {
	tlsConfig, tlsErr := buildP2PTLSConfig(cfg)
	if tlsErr != nil {
		log.Printf("CRITICAL: P2P TLS configuration invalid: %v", tlsErr)
		return nil, false
	}
	if tlsConfig == nil {
		log.Printf("CRITICAL: P2P transport is running without TLS — all P2P traffic is plaintext. Configure tls_cert_file, tls_key_file, and tls_ca_file under [p2p] for production.")
	}
	transport := p2p.NewTCPTransport(p2p.TCPTransportConfig{
		LocalID:      int32(serverId),
		AuthFunc:     func(id int32) bool { return id >= 0 && int(id) < len(daemons) },
		TLSConfig:    tlsConfig,
		WriteTimeout: time.Duration(cfg.P2P.WriteTimeout) * time.Second,
		ReadTimeout:  time.Duration(cfg.P2P.ReadTimeout) * time.Second,
	})
	if err := transport.Listen(gossipAddr); err != nil {
		log.Printf("P2P: failed to listen on %s: %v", gossipAddr, err)
		return nil, false
	}
	return transport, true
}

// dialBootstrapPeers dials every configured peer's gossip address.
func dialBootstrapPeers(cfg common.Configuration, serverId int, daemons []*common.Daemon, transport *p2p.TCPTransport) {
	for i, d := range daemons {
		if i == serverId {
			continue
		}
		dHost, _, _ := net.SplitHostPort(d.Host)
		peerAddr := net.JoinHostPort(dHost, strconv.Itoa(gossipBasePort(cfg)+i))
		if _, err := transport.Dial(int32(i), peerAddr); err != nil {
			log.Printf("P2P: failed to dial bootstrap peer %d at %s: %v", i, peerAddr, err)
		}
	}
}

// installCoordination wires controller election, the health monitor, and SWIM
// suspicion-driven lease degradation.
func installCoordination(ctx context.Context, cfg common.Configuration, leaseManager *p2p.LeaseManager, gossip *p2p.Gossiper) {
	// #1144: elect the metrics-controller role instead of pinning it to node 0.
	if cfg.Coordination.Enabled {
		installMetricsControllerElection(ctx, cfg.Coordination.MetricsControllerLeaseTTL, leaseManager)
	}
	// Coordinator failover Phase 2: step down proactively when this node is
	// running out of CPU, memory, or goroutines.
	if monitor := newCoordinationHealthMonitor(cfg.CoordinationFailover, leaseManager); monitor != nil {
		go monitor.Run(ctx)
		log.Printf("P2P: coordination health monitor enabled (interval=%ds, cpu>%.0f%%, mem>%.0f%%, goroutines>%d)",
			cfg.CoordinationFailover.Interval, cfg.CoordinationFailover.CPUThreshold,
			cfg.CoordinationFailover.MemoryThreshold, cfg.CoordinationFailover.GoroutineThreshold)
	}
	// Coordinator failover Phase 1: degrade leases as soon as SWIM suspects a
	// peer, instead of waiting for the lease TTL.
	gossip.OnPeerStateChange(func(peerID int32, state p2p.PeerState) {
		if state == p2p.PeerStateSuspect || state == p2p.PeerStateOffline {
			if ferr := leaseManager.OnPeerFailure(peerID); ferr != nil {
				log.Printf("P2P: lease failover for peer %d failed: %v", peerID, ferr)
			}
		}
	})
}

func bootstrapP2P(ctx context.Context, cfg common.Configuration, serverId int, daemons []*common.Daemon, store storage.Store, rebuildSrc *DaemonRebuildSource, loadSampler func() p2p.PeerLoad) (*p2p.ScatterGather, *p2p.LeaseManager, *p2p.OPRFProvider, *p2p.Gossiper) {
	gossipAddr := resolveGossipAddr(cfg, serverId, daemons)
	transport, ok := startP2PTransport(cfg, serverId, daemons, gossipAddr)
	if !ok {
		return nil, nil, nil, nil
	}

	gossipCfg := p2p.GossipConfig{
		LocalID:           int32(serverId),
		HeartbeatInterval: time.Duration(cfg.P2P.GossipInterval) * time.Second,
		SuspicionTimeout:  time.Duration(cfg.P2P.SuspicionTimeout) * time.Second,
		Fanout:            cfg.P2P.Fanout,
		PingTimeout:       time.Duration(cfg.P2P.PingTimeout) * time.Millisecond,
		IndirectPingCount: cfg.P2P.IndirectPingCount,
		RTTAlpha:          0.25,
		Phi: p2p.PhiConfig{
			Mode:       cfg.P2P.PhiAccrualMode,
			WindowSize: cfg.P2P.PhiWindowSize,
			MinSamples: cfg.P2P.PhiMinSamples,
			Threshold:  cfg.P2P.PhiThreshold,
		},
	}

	gossip := p2p.NewGossiper(gossipCfg, transport)

	// R11 (#1260): answer and issue live blob-presence probes so a rebalance
	// pass can detect failure-domain concentration without moving bytes.
	if cs, ok := store.(*storage.CASStore); ok {
		presence := p2p.NewBlobPresenceProvider(int32(serverId), transport, cs)
		gossip.SetBlobPresenceProvider(presence)
		setBlobProbe(presence.HasBlob)
	}

	// R11: a joining peer now owns blobs this node holds — migrate them.
	rbRunner := newJoinMigrator(ctx, cfg, serverId, store, rebuildSrc)

	gossip.OnJoin(joinHandler(ctx, rbRunner))
	gossip.OnLeave(func(peerID int32) {
		log.Printf("P2P: peer %d left cluster", peerID)
	})

	queryHandler := NewStorageQueryHandler(store)
	scatterGather := p2p.NewScatterGather(int32(serverId), transport, queryHandler)
	leaseManager := p2p.NewLeaseManager(int32(serverId), transport)

	// Threshold-OPRF provider: this daemon evaluates its own share and gathers
	// peer evaluations over P2P. The evaluator never logs or persists the
	// blinded tag.
	var oprfProvider *p2p.OPRFProvider
	if cfg.Global.OPRFEnabled {
		evaluator, oErr := newOPRFShareEvaluator(daemons[serverId])
		if oErr != nil {
			log.Printf("P2P: OPRF evaluator not configured: %v", oErr)
			return nil, nil, nil, nil
		}
		oprfProvider = p2p.NewOPRFProvider(int32(serverId), transport, evaluator)
	}

	// R10 follow-up (#1233): replicate version records across the object's
	// replica set so version listing/get/lock agree on every node.
	if provider := wireVersionReplication(ctx, cfg, daemons, int32(serverId), store, transport, gossip); provider != nil {
		startHintReplaySweep(ctx, provider, hintReplayInterval(cfg))
	}

	// R11 step 1 (#1261): publish this node's load on every gossip interval.
	gossip.SetLoadProvider(loadSampler)
	if cfg.ReplicationOrder.Enabled && cfg.ReplicationOrder.GossipAggregation {
		installPeerDigestSource(transport)
	}
	// R11 (#1261): shedding prefers peers that are not saturated.
	setPeerLoadSource(gossip.PeerLoad)
	gossip.SetScatterGather(scatterGather)
	leaseManager.SetClusterSize(len(daemons))
	gossip.SetLeaseManager(leaseManager)
	installCoordination(ctx, cfg, leaseManager, gossip)
	if oprfProvider != nil {
		gossip.SetOPRFProvider(oprfProvider)
	}

	dialBootstrapPeers(cfg, serverId, daemons, transport)

	leaseManager.Start()
	gossip.Run()

	log.Printf("P2P: gossip started, node %d, %d peers connected", serverId, transport.Peers().Count())

	go func() {
		<-ctx.Done()
		leaseManager.Stop()
		gossip.Close()
		transport.Close()
	}()

	return scatterGather, leaseManager, oprfProvider, gossip
}

// downgradeToServerSideMode finds the next mode in replicationOrder that is NOT
// in clientSideModes, starting from the position after the current mode.
// If the current mode is already server-side (not in clientSideModes), it is
// returned as-is. If no suitable mode is found, falls back to ReplicationNone (0)
// to ensure the file is at least stored locally.
func downgradeToServerSideMode(currentMode int, replicationOrder []int, clientSideModes []int) int {
	if !isClientSideMode(currentMode, clientSideModes) {
		return currentMode
	}
	startIdx := findReplicationModeIndex(replicationOrder, currentMode)
	if m, ok := firstServerSideMode(replicationOrder, startIdx, len(replicationOrder), clientSideModes); ok {
		return m
	}
	// No server-side mode found after current position — scan from the beginning.
	if m, ok := firstServerSideMode(replicationOrder, 0, startIdx, clientSideModes); ok {
		return m
	}
	return common.ReplicationNone
}

func isClientSideMode(mode int, clientSideModes []int) bool {
	for _, csm := range clientSideModes {
		if mode == csm {
			return true
		}
	}
	return false
}

func findReplicationModeIndex(order []int, target int) int {
	for i, mode := range order {
		if mode == target {
			return i + 1
		}
	}
	return 0
}

func firstServerSideMode(order []int, from, to int, clientSideModes []int) (int, bool) {
	for i := from; i < to && i < len(order); i++ {
		if !isClientSideMode(order[i], clientSideModes) {
			return order[i], true
		}
	}
	return 0, false
}

// startSecretsReloadWatcher installs a SIGHUP handler and blocks in the reload
// loop until ctx is done. It is a no-op when secrets management is disabled
// (rotationMgr == nil). Call it with `go`.
func startSecretsReloadWatcher(ctx context.Context, rotationMgr *common.RotationManager) {
	if rotationMgr == nil {
		return
	}
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGHUP)
	defer signal.Stop(sigCh)
	watchSecretsReload(ctx, rotationMgr, sigCh)
}

// watchSecretsReload reloads secrets on every SIGHUP until ctx is done.
// Extracted from Daemon so the signal-driven reload loop is unit-testable.
func watchSecretsReload(ctx context.Context, rotationMgr *common.RotationManager, sigCh <-chan os.Signal) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-sigCh:
			log.Println("R9: SIGHUP received, reloading secrets")
			if rerr := rotationMgr.Reload(ctx); rerr != nil {
				log.Printf("R9: SIGHUP reload failed: %v", rerr)
			}
		}
	}
}

// initSecretsManager initializes the R9 key registry and rotation manager.
// When secrets management is disabled it returns (nil, nil). Otherwise it
// returns the rotation manager and the registry's BoltDB handle, which the
// caller must close. Any initialization failure degrades gracefully.
func initSecretsManager(ctx context.Context, cfg common.Configuration, dataDir string) (*common.RotationManager, *bbolt.DB) {
	if !cfg.Secrets.Enabled {
		return nil, nil
	}

	// Use a dedicated file: bbolt takes an exclusive lock, and the CAS store
	// already opens <dataDir>/momo.db. Opening the same file twice deadlocks.
	keyDB, err := bbolt.Open(filepath.Join(dataDir, "keys.db"), 0600, nil)
	if err != nil {
		log.Printf("⚠️ Failed to open key registry DB: %v (secrets management disabled)", err)
		return nil, nil
	}

	keyRegistry, err := common.NewKeyRegistry(keyDB)
	if err != nil {
		log.Printf("⚠️ Failed to create key registry: %v (secrets management disabled)", err)
		return nil, keyDB
	}

	provider, err := common.BuildProviderChain(cfg.Secrets)
	if err != nil {
		log.Printf("⚠️ Failed to build secret provider chain: %v (secrets management disabled)", err)
		return nil, keyDB
	}

	gracePeriod := cfg.Secrets.RotationGracePeriod
	if gracePeriod <= 0 {
		gracePeriod = 24 * time.Hour
	}
	rotationMgr := common.NewRotationManager(keyRegistry, provider, gracePeriod)
	rotationMgr.SetAuditDB(keyDB)
	rotationMgr.RegisterReloadHook(func() {
		log.Println("R9: Secrets reloaded via hot reload")
	})
	if cfg.Secrets.RotationInterval > 0 {
		rotationMgr.Start(ctx, cfg.Secrets.RotationInterval)
	}
	log.Printf("R9: Secrets management enabled (sources: %v, rotation: %v)", cfg.Secrets.Sources, cfg.Secrets.RotationInterval)
	return rotationMgr, keyDB
}

// startLifecycleWorker runs the R10 lifecycle engine on a fixed interval until
// ctx is canceled. A store without lifecycle support makes it inert.
func startLifecycleWorker(ctx context.Context, store storage.Store, bucket string, interval time.Duration) {
	engine, ok := store.(interface {
		EvaluateLifecycle(string, time.Time) (storage.LifecycleOutcome, error)
	})
	if !ok {
		return
	}
	go func() {
		defer common.RecoverClose("lifecycle worker", nil)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				out, err := engine.EvaluateLifecycle(bucket, now)
				if err != nil {
					log.Printf("AUDIT: lifecycle evaluation failed for %s: %v", bucket, common.SanitizeLog(err.Error()))
					continue
				}
				if out.Expired > 0 || out.Transitioned > 0 {
					log.Printf("AUDIT: lifecycle applied to %s: expired=%d transitioned=%d", bucket, out.Expired, out.Transitioned)
				}
			}
		}
	}()
}
