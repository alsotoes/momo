package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/metrics"
	"github.com/alsotoes/momo/src/p2p"
	"github.com/alsotoes/momo/src/replication_order"
	"github.com/alsotoes/momo/src/storage"
	"github.com/alsotoes/momo/src/transport"
)

const headerContentType = "Content-Type"

// securityHeadersMiddleware adds standard security headers to HTTP responses.
// 🛡️ Sentinel: Medium priority enhancement to prevent XSS, clickjacking, and MIME sniffing.
func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
		next.ServeHTTP(w, r)
	})
}

// storageStatsProvider is the optional scrape-time storage/CAS gauge source
// implemented by *storage.CASStore (R5 phase 2, #933).
type storageStatsProvider interface {
	Stats() (blobCount int64, storedBytes int64, err error)
	DataDir() string
	GCMetrics() (runs uint64, evicted uint64)
	GetDiskUsage() (used, free uint64, err error)
	ScrubStatus() (running bool, lastRun int64, errors uint64)
}

// rawSpaceStatsProvider is the optional raw-backend space source (#1460).
type rawSpaceStatsProvider interface {
	RawSpaceStats() (used, free, fragmented, capacity int64, ok bool)
}

// metadataHintStatsProvider is the optional scrape-time pending-hint source
// implemented by CASStore (#1446).
type metadataHintStatsProvider interface {
	MetadataHintStats() (pending int64, oldestUnixNano int64, err error)
}

// accessHeatStatsProvider is the optional bounded access-heat telemetry source
// implemented by CASStore (#1442).
type accessHeatStatsProvider interface {
	AccessHeatStats() storage.AccessHeatStats
}

// readCacheStatsProvider is the optional bounded read-cache source (#1466).
type readCacheStatsProvider interface {
	ReadCacheStats() storage.ReadCacheStats
}

// pinStatsProvider is the optional active GC-pin source (#1577).
type pinStatsProvider interface {
	PinStats() (active int, err error)
}

// recoveryQoSStatsProvider is the optional background QoS source (#1439).
type recoveryQoSStatsProvider interface {
	RecoveryQoS() *storage.RecoveryQoS
}

// clusterStatsProvider is the optional scrape-time P2P/cluster gauge source
// (R5 phase 3, #933). Implemented by the p2p transport/lease/scatter wiring.
type clusterStatsProvider interface {
	PeerCount() int
	PeerStateCount(state int) int
	AvgPingLatencySeconds() float64
	ActiveLeases() int
	ScatterCounters() (queries, timeouts uint64)
	GetReplicationStatus() (mode string, pending int)
	PeerLoads() []PeerLoadSample
	CoordinationCounters() (handoffs, quorumLoss uint64)
	LeaseContentions() uint64
}

// PeerLoadSample is one peer's last published load report.
type PeerLoadSample struct {
	PeerID           int32
	DiskUsedPercent  uint8
	InflightRequests uint32
}

// swinState constants mirrored from the p2p package so the exporter does not
// import the p2p types just to distinguish gauge labels.
const (
	peerStateAlive   = 0
	peerStateSuspect = 1
	peerStateOffline = 2
)

// MetricsCollector tracks server-level metrics for Prometheus export.
type MetricsCollector struct {
	connectionsTotal  atomic.Uint64
	uploadsTotal      atomic.Uint64
	downloadsTotal    atomic.Uint64
	deletesTotal      atomic.Uint64
	replicationTotal  atomic.Uint64
	errorsTotal       atomic.Uint64
	activeConnections atomic.Int64
	bytesUploaded     atomic.Uint64
	bytesDownloaded   atomic.Uint64
	rebalanceMoved    atomic.Uint64
	rebalanceBytes    atomic.Uint64
	rebalanceCycles   atomic.Uint64
	rebalanceFailures atomic.Uint64

	// #1438 placement identity status.
	placementFingerprint atomic.Value
	placementMismatch    atomic.Bool

	// #1450 auto-drain counters and status.
	autoDrainTriggers  atomic.Uint64
	autoDrainCompleted atomic.Uint64
	autoDrainAborts    atomic.Uint64
	autoDrainStatus    func() AutoDrainStatus

	// #1451 load-aware read redirection counters.
	loadRedirectAttempts   atomic.Uint64
	loadRedirectSuccesses  atomic.Uint64
	loadRedirectFallbacks  atomic.Uint64
	loadRedirectRejections atomic.Uint64
	loadRedirectCohesion   atomic.Uint64

	// R8 (#1319): refusals that leave no completed operation behind.
	authzDenials  atomic.Uint64
	quotaRefusals atomic.Uint64

	// R8 (#1307): audit retention pruning.
	auditPruneRuns   atomic.Uint64
	auditPrunedTotal atomic.Uint64
	startTime        time.Time
	hostname         string

	// R5 phase 2: dedup + GC counters (incremented in server + storage paths).
	dedupHitsTotal   atomic.Uint64
	gcRunsTotal      atomic.Uint64
	gcEvictedBytes   atomic.Uint64
	replicationBytes atomic.Uint64
	replicationFails atomic.Uint64

	// R5 phase 2/3: scrape-time providers (optional; nil-ped gracefully).
	storageOverride storageStatsProvider
	clusterOverride clusterStatsProvider

	// R5 phase 4: opt-in fixed-bucket latency histograms (atomic only).
	histogramsEnabled atomic.Bool
	requestLatency    atomicLatencyHist
	replicationLat    atomicLatencyHist

	// learnedState optionally supplies the runtime-learned inventory rendered
	// by /health/detailed (#1287). Nil omits the block (backward compatible).
	learnedState func() *LearnedState

	// replicationTelemetry optionally supplies clock-skew guard observations
	// and refusals (#1447). Nil renders zero Prometheus series and omits the
	// health block.
	replicationTelemetry func() ReplicationStateTelemetry

	// connectionCapacity optionally supplies the admission-capacity probe
	// basis and live limit (#1448). Nil renders zero gauges and omits the
	// health block.
	connectionCapacity func() ConnectionCapacityInfo

	// gossipTunables optionally supplies the live gossip/SWIM tunables
	// snapshot (#1449). Nil renders zero gauges and omits the health block.
	gossipTunables func() p2p.GossipTunables

	// gossipHeartbeatStats optionally supplies heartbeat compression counters
	// (#1618). Nil renders zero counters.
	gossipHeartbeatStats func() p2p.HeartbeatStats

	// phiStatus optionally supplies the phi-accrual failure detector status
	// (#1459). Nil renders zero gauges/counters and omits the health block.
	phiStatus func() p2p.PhiStatus

	// loadRedirectStatus optionally supplies load-redirect counters (#1451).
	// Nil renders zero gauges/counters and omits the health block.
	loadRedirectStatus func() LoadRedirectStatus

	reloadTunablesMu sync.RWMutex
	reloadTunables   func([]byte) error
}

// AccessHeatHealth is the /health/detailed access-heat telemetry block (#1442).
type AccessHeatHealth struct {
	Enabled           bool   `json:"enabled"`
	BucketCapacity    int    `json:"bucket_capacity"`
	BucketsUsed       int    `json:"buckets_used"`
	TotalObservations uint64 `json:"total_observations"`
	EvictionsHot      uint64 `json:"evictions_hot"`
	EvictionsFallback uint64 `json:"evictions_fallback"`
}

// PlacementHealth is the /health/detailed placement identity block (#1438).
type PlacementHealth struct {
	Fingerprint string `json:"fingerprint"`
	Mismatch    bool   `json:"mismatch"`
}

// SetPlacementStatus records local placement fingerprint and mismatch state.
func (m *MetricsCollector) SetPlacementStatus(fp string, mismatch bool) {
	if fp != "" {
		m.placementFingerprint.Store(fp)
	}
	m.placementMismatch.Store(mismatch)
}

// AutoDrainHealth is the /health/detailed self-drain block (#1450).
type AutoDrainHealth struct {
	Enabled              bool    `json:"enabled"`
	Draining             bool    `json:"draining"`
	Triggered            uint64  `json:"triggered"`
	Completed            uint64  `json:"completed"`
	Aborted              uint64  `json:"aborted"`
	ConsecutiveUnhealthy int     `json:"consecutive_unhealthy"`
	LastReason           string  `json:"last_reason,omitempty"`
	DiskPercent          float64 `json:"disk_percent"`
	MemoryPercent        float64 `json:"memory_percent"`
	Goroutines           int     `json:"goroutines"`
	ReadLatencyMs        float64 `json:"read_latency_ms"`
}

// ReadCacheHealth is the /health/detailed server read-cache block (#1466).
type ReadCacheHealth struct {
	Enabled     bool   `json:"enabled"`
	Entries     int    `json:"entries"`
	Bytes       int64  `json:"bytes"`
	MaxBytes    int64  `json:"max_bytes"`
	TTLSeconds  int    `json:"ttl_seconds"`
	Hits        uint64 `json:"hits"`
	Misses      uint64 `json:"misses"`
	Evictions   uint64 `json:"evictions"`
	Expirations uint64 `json:"expirations"`
}

// LoadRedirectHealth is the /health/detailed load-redirect block (#1451).
type LoadRedirectHealth struct {
	Enabled          bool    `json:"enabled"`
	Attempts         uint64  `json:"attempts"`
	Successes        uint64  `json:"successes"`
	Fallbacks        uint64  `json:"fallbacks"`
	Rejections       uint64  `json:"rejections"`
	Cohesion         uint64  `json:"cohesion"`
	CooldownSeconds  int     `json:"cooldown_seconds"`
	CohesionRatio    float64 `json:"cohesion_ratio"`
	CohesionMinPeers int     `json:"cohesion_min_peers"`
}

// PhiFailureDetectorHealth is the /health/detailed phi detector block (#1459).
type PhiFailureDetectorHealth struct {
	Mode               string             `json:"mode"`
	WindowSize         int                `json:"window_size"`
	MinSamples         int                `json:"min_samples"`
	Threshold          float64            `json:"threshold"`
	Scores             map[string]float64 `json:"scores"`
	ThresholdCrossings uint64             `json:"threshold_crossings"`
	Suspicions         uint64             `json:"suspicions"`
}

// GossipTunablesHealth is the /health/detailed gossip tunables block (#1449).
type GossipTunablesHealth struct {
	HeartbeatIntervalMs int64  `json:"heartbeat_interval_ms"`
	SuspicionTimeoutMs  int64  `json:"suspicion_timeout_ms"`
	PingTimeoutMs       int64  `json:"ping_timeout_ms"`
	Fanout              int    `json:"fanout"`
	IndirectPingCount   int    `json:"indirect_ping_count"`
	Version             uint64 `json:"version"`
	Source              string `json:"source"`
}

// SetLearnedState installs the learned-state provider for /health/detailed.
func (m *MetricsCollector) SetLearnedState(fn func() *LearnedState) {
	m.learnedState = fn
}

// SetReplicationStateTelemetry installs the replication clock-skew telemetry
// provider (#1447).
func (m *MetricsCollector) SetReplicationStateTelemetry(fn func() ReplicationStateTelemetry) {
	m.replicationTelemetry = fn
}

// SetConnectionCapacity installs the admission-capacity provider (#1448).
func (m *MetricsCollector) SetConnectionCapacity(fn func() ConnectionCapacityInfo) {
	m.connectionCapacity = fn
}

// SetGossipTunables installs the gossip/SWIM tunables provider (#1449).
func (m *MetricsCollector) SetGossipTunables(fn func() p2p.GossipTunables) {
	m.gossipTunables = fn
}

// SetGossipHeartbeatStats installs the heartbeat compression counter provider
// (#1618).
func (m *MetricsCollector) SetGossipHeartbeatStats(fn func() p2p.HeartbeatStats) {
	m.gossipHeartbeatStats = fn
}

// heartbeatStatsNow tolerates a panicking provider (Rule 37).
func (m *MetricsCollector) heartbeatStatsNow() (st p2p.HeartbeatStats) {
	if m.gossipHeartbeatStats == nil {
		return st
	}
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: panic in gossip heartbeat stats provider: %v", r)
		}
	}()
	return m.gossipHeartbeatStats()
}

// writeGossipHeartbeatMetrics emits heartbeat compression counters (#1618).
func (m *MetricsCollector) writeGossipHeartbeatMetrics(w io.Writer) {
	st := m.heartbeatStatsNow()
	_, _ = fmt.Fprintf(w, "# HELP momo_gossip_heartbeat_compressed_total Compressed gossip heartbeats sent.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_gossip_heartbeat_compressed_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_gossip_heartbeat_compressed_total %d\n", st.Compressed)
	_, _ = fmt.Fprintf(w, "# HELP momo_gossip_heartbeat_plain_total Uncompressed gossip heartbeats sent.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_gossip_heartbeat_plain_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_gossip_heartbeat_plain_total %d\n", st.Plain)
	_, _ = fmt.Fprintf(w, "# HELP momo_gossip_heartbeat_rejected_total Compressed gossip heartbeats rejected.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_gossip_heartbeat_rejected_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_gossip_heartbeat_rejected_total %d\n", st.Rejected)
}

// SetPhiStatus installs the phi-accrual failure detector provider (#1459).
func (m *MetricsCollector) SetPhiStatus(fn func() p2p.PhiStatus) {
	m.phiStatus = fn
}

// phiStatusNow tolerates a panicking provider (Rule 37).
func (m *MetricsCollector) phiStatusNow() (st *p2p.PhiStatus) {
	if m.phiStatus == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in phi status provider: %v (errno=%d)", r, syscall.EIO)
			st = nil
		}
	}()
	snap := m.phiStatus()
	return &snap
}

// SetReloadTunables installs the admin reload-tunables callback (#1449).
func (m *MetricsCollector) SetReloadTunables(fn func([]byte) error) {
	m.reloadTunablesMu.Lock()
	m.reloadTunables = fn
	m.reloadTunablesMu.Unlock()
}

func (m *MetricsCollector) reloadTunablesNow() func([]byte) error {
	m.reloadTunablesMu.RLock()
	defer m.reloadTunablesMu.RUnlock()
	return m.reloadTunables
}

// gossipTunablesNow tolerates a panicking provider (Rule 37).
func (m *MetricsCollector) gossipTunablesNow() (t *p2p.GossipTunables) {
	if m.gossipTunables == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in gossip tunables provider: %v (errno=%d)", r, syscall.EIO)
			t = nil
		}
	}()
	snap := m.gossipTunables()
	return &snap
}

// connectionCapacityNow tolerates a panicking provider (Rule 37).
func (m *MetricsCollector) connectionCapacityNow() (info *ConnectionCapacityInfo) {
	if m.connectionCapacity == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in connection capacity provider: %v (errno=%d)", r, syscall.EIO)
			info = nil
		}
	}()
	snap := m.connectionCapacity()
	return &snap
}

// ReplicationClockSkewHealth is the /health/detailed clock-skew block (#1447).
type ReplicationClockSkewHealth struct {
	MaxObservedSkewSeconds float64 `json:"max_observed_skew_seconds"`
	RefusalCount           uint64  `json:"refusal_count"`
	LastRefusalUnixNano    int64   `json:"last_refusal_unix_nano"`
	LastRefusalSource      string  `json:"last_refusal_source"`
}

// MetadataHintsHealth is the /health/detailed metadata-hint backlog block (#1446).
type MetadataHintsHealth struct {
	Pending          int64   `json:"pending"`
	OldestUnixNano   int64   `json:"oldest_unix_nano"`
	ReplayLagSeconds float64 `json:"replay_lag_seconds"`
}

// replicationTelemetryNow tolerates a panicking provider (Rule 37).
func (m *MetricsCollector) replicationTelemetryNow() (t *ReplicationStateTelemetry) {
	if m.replicationTelemetry == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in replication telemetry provider: %v (errno=%d)", r, syscall.EIO)
			t = nil
		}
	}()
	snap := m.replicationTelemetry()
	return &snap
}

// histogramBucketsSeconds are the fixed <= bucket upper bounds for the
// request/replication latency histograms (R5 phase 4, #933).
var histogramBucketsSeconds = []float64{0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1, 2, 5, 10}

// atomicLatencyHist is a fixed-bucket Prometheus histogram backed only by
// sync/atomic counters (spec §no-external-deps). Buckets are cumulative
// le-bounds; counts and sumSeconds are atomic.
type atomicLatencyHist struct {
	counts     []atomic.Uint64
	totalCount atomic.Uint64
	totalSumNs atomic.Uint64
}

func newAtomicLatencyHist() atomicLatencyHist {
	return atomicLatencyHist{counts: make([]atomic.Uint64, len(histogramBucketsSeconds))}
}

func (h *atomicLatencyHist) observe(d time.Duration) {
	ns := uint64(d)
	if ns < 0 {
		ns = 0
	}
	h.totalCount.Add(1)
	h.totalSumNs.Add(ns)
	sec := d.Seconds()
	for i := range histogramBucketsSeconds {
		if sec <= histogramBucketsSeconds[i] {
			h.counts[i].Add(1)
		}
	}
}

// histSamples returns the cumulative bucket counts, total count, and total sum
// in seconds for the histogram.
func (h *atomicLatencyHist) samples() ([]uint64, uint64, float64) {
	out := make([]uint64, len(h.counts))
	for i := range h.counts {
		out[i] = h.counts[i].Load()
	}
	return out, h.totalCount.Load(), float64(h.totalSumNs.Load()) / 1e9
}

// NewMetricsCollector creates a new MetricsCollector.
// The process hostname is resolved once at construction and cached, so it is
// not re-fetched via a syscall on every /metrics scrape.
func NewMetricsCollector() *MetricsCollector {
	hostname, err := os.Hostname()
	if err != nil {
		hostname = "unknown"
		log.Printf("AUDIT: os.Hostname() failed: %v", err)
	}
	return &MetricsCollector{
		startTime:      time.Now(),
		hostname:       hostname,
		requestLatency: newAtomicLatencyHist(),
		replicationLat: newAtomicLatencyHist(),
	}
}

// IncConnections records a new accepted connection (total and active).
func (m *MetricsCollector) IncConnections() { m.connectionsTotal.Add(1); m.activeConnections.Add(1) }

// DecConnections records a closed connection (active count).
func (m *MetricsCollector) DecConnections() { m.activeConnections.Add(-1) }

// IncUploads records a completed upload.
func (m *MetricsCollector) IncUploads() { m.uploadsTotal.Add(1) }

// IncDownloads records a completed download.
func (m *MetricsCollector) IncDownloads() { m.downloadsTotal.Add(1) }

// IncDeletes records a completed delete.
func (m *MetricsCollector) IncDeletes() { m.deletesTotal.Add(1) }

// IncReplication records a replication forward.
func (m *MetricsCollector) IncReplication() { m.replicationTotal.Add(1) }

// IncErrors records an operation error.
func (m *MetricsCollector) IncErrors() { m.errorsTotal.Add(1) }

// IncAuthzDenial records a request refused by authorization (R8, #1319).
func (m *MetricsCollector) IncAuthzDenial() { m.authzDenials.Add(1) }

// IncQuotaRefusal records a write refused by a tenant quota (R8, #1319).
func (m *MetricsCollector) IncQuotaRefusal() { m.quotaRefusals.Add(1) }

// AddBytesUploaded adds n bytes to the uploaded-byte counter.
func (m *MetricsCollector) AddBytesUploaded(n uint64) { m.bytesUploaded.Add(n) }

// AddBytesDownloaded adds n bytes to the downloaded-byte counter.
func (m *MetricsCollector) AddBytesDownloaded(n uint64) { m.bytesDownloaded.Add(n) }

// IncDedupHits records a content-addressable dedup hit (R5 phase 2).
func (m *MetricsCollector) IncDedupHits() { m.dedupHitsTotal.Add(1) }

// AddBytesReplicated records bytes forwarded during replication (R5 phase 3).
func (m *MetricsCollector) AddBytesReplicated(n uint64) {
	m.replicationTotal.Add(1)
	m.replicationBytes.Add(n)
}

// IncReplicationFailures records a replication forwarding failure (R5 phase 3).
func (m *MetricsCollector) IncReplicationFailures() { m.replicationFails.Add(1) }

// ActiveConnections reports the current number of open connections (used by
// the gossip load publisher, R11 step 1).
func (m *MetricsCollector) ActiveConnections() uint32 {
	n := m.activeConnections.Load()
	if n < 0 {
		return 0
	}
	return uint32(n)
}

// IncRebalanceMoved counts blobs relocated by the R11 rebalance path.
func (m *MetricsCollector) IncRebalanceMoved() { m.rebalanceMoved.Add(1) }

// AddRebalanceBytes counts bytes relocated by the R11 rebalance path.
func (m *MetricsCollector) AddRebalanceBytes(n uint64) { m.rebalanceBytes.Add(n) }

// IncRebalanceCycles counts rebalance evaluations.
func (m *MetricsCollector) IncRebalanceCycles() { m.rebalanceCycles.Add(1) }

// IncAuditPruneRun records one audit-retention pruning pass.
func (m *MetricsCollector) IncAuditPruneRun() { m.auditPruneRuns.Add(1) }

// AddAuditPruned counts audit entries removed by retention pruning.
func (m *MetricsCollector) AddAuditPruned(n uint64) { m.auditPrunedTotal.Add(n) }

// IncRebalanceFailures counts rebalance pushes that failed or were aborted.
func (m *MetricsCollector) IncRebalanceFailures() { m.rebalanceFailures.Add(1) }

// #1450 auto-drain counters/status.
func (m *MetricsCollector) IncAutoDrainTriggers()  { m.autoDrainTriggers.Add(1) }
func (m *MetricsCollector) IncAutoDrainCompleted() { m.autoDrainCompleted.Add(1) }
func (m *MetricsCollector) IncAutoDrainAborts()    { m.autoDrainAborts.Add(1) }
func (m *MetricsCollector) SetAutoDrainStatus(fn func() AutoDrainStatus) {
	m.autoDrainStatus = fn
}

// AverageRequestLatencyMs returns the mean recorded request latency in ms.
func (m *MetricsCollector) AverageRequestLatencyMs() float64 {
	_, count, sum := m.requestLatency.samples()
	if count == 0 {
		return 0
	}
	return (sum / float64(count)) * 1000
}

// #1451 load-redirect counters.
func (m *MetricsCollector) IncLoadRedirectAttempts()   { m.loadRedirectAttempts.Add(1) }
func (m *MetricsCollector) IncLoadRedirectSuccesses()  { m.loadRedirectSuccesses.Add(1) }
func (m *MetricsCollector) IncLoadRedirectFallbacks()  { m.loadRedirectFallbacks.Add(1) }
func (m *MetricsCollector) IncLoadRedirectRejections() { m.loadRedirectRejections.Add(1) }
func (m *MetricsCollector) IncLoadRedirectCohesion()   { m.loadRedirectCohesion.Add(1) }

// SetLoadRedirectStatus installs the optional #1451 load-redirect snapshot.
func (m *MetricsCollector) SetLoadRedirectStatus(fn func() LoadRedirectStatus) {
	m.loadRedirectStatus = fn
}

// SetStorageStats installs the optional scrape-time storage/CAS gauge source
// (R5 phase 2). A nil source is allowed and skips those gauges.
func (m *MetricsCollector) SetStorageStats(s storageStatsProvider) { m.storageOverride = s }

// SetClusterStats installs the optional scrape-time P2P/cluster gauge source
// (R5 phase 3). A nil source is allowed and skips those gauges.
func (m *MetricsCollector) SetClusterStats(c clusterStatsProvider) { m.clusterOverride = c }

// SetLatencyHistogramsEnabled toggles R5 phase 4 histograms. When false
// (default) there is zero overhead on the request path.
func (m *MetricsCollector) SetLatencyHistogramsEnabled(enabled bool) {
	m.histogramsEnabled.Store(enabled)
}

// HistogramsEnabled reports whether latency histograms are armed (R5 phase 4).
// Callers must check before capturing time.Now() to keep disabled path free of
// timing cost.
func (m *MetricsCollector) HistogramsEnabled() bool { return m.histogramsEnabled.Load() }

// LatencyEnabled implements transport.LatencyRecorder (R5 phase 4).
func (m *MetricsCollector) LatencyEnabled() bool { return m.histogramsEnabled.Load() }

// RecordRequestLatency observes an operation's duration into
// momo_request_latency_seconds. A no-op when disabled; the caller already
// guarded with HistogramsEnabled().
func (m *MetricsCollector) RecordRequestLatency(op string, d time.Duration) {
	m.requestLatency.observe(d)
}

// RecordOperationLatency is an alias for transport-facing recording.
func (m *MetricsCollector) RecordOperationLatency(op string, d time.Duration) {
	m.requestLatency.observe(d)
}

// RecordReplicationLatency observes a replication transfer's duration into
// momo_replication_latency_seconds.
func (m *MetricsCollector) RecordReplicationLatency(d time.Duration) {
	m.replicationLat.observe(d)
}

func (m *MetricsCollector) writeMetrics(w io.Writer) {
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)

	uptime := time.Since(m.startTime).Seconds()

	fmt.Fprintf(w, "# HELP momo_connections_total Total number of connections accepted.\n")
	fmt.Fprintf(w, "# TYPE momo_connections_total counter\n")
	fmt.Fprintf(w, "momo_connections_total %d\n", m.connectionsTotal.Load())

	fmt.Fprintf(w, "# HELP momo_active_connections Current number of active connections.\n")
	fmt.Fprintf(w, "# TYPE momo_active_connections gauge\n")
	fmt.Fprintf(w, "momo_active_connections %d\n", m.activeConnections.Load())

	fmt.Fprintf(w, "# HELP momo_uploads_total Total number of file uploads.\n")
	fmt.Fprintf(w, "# TYPE momo_uploads_total counter\n")
	fmt.Fprintf(w, "momo_uploads_total %d\n", m.uploadsTotal.Load())

	fmt.Fprintf(w, "# HELP momo_downloads_total Total number of file downloads.\n")
	fmt.Fprintf(w, "# TYPE momo_downloads_total counter\n")
	fmt.Fprintf(w, "momo_downloads_total %d\n", m.downloadsTotal.Load())

	fmt.Fprintf(w, "# HELP momo_deletes_total Total number of file deletes.\n")
	fmt.Fprintf(w, "# TYPE momo_deletes_total counter\n")
	fmt.Fprintf(w, "momo_deletes_total %d\n", m.deletesTotal.Load())

	_, _ = fmt.Fprintf(w, "# HELP momo_rebalance_blobs_moved_total Blobs relocated by the rebalance loop.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_rebalance_blobs_moved_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_rebalance_blobs_moved_total %d\n", m.rebalanceMoved.Load())

	_, _ = fmt.Fprintf(w, "# HELP momo_rebalance_bytes_moved_total Bytes relocated by the rebalance loop.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_rebalance_bytes_moved_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_rebalance_bytes_moved_total %d\n", m.rebalanceBytes.Load())

	_, _ = fmt.Fprintf(w, "# HELP momo_rebalance_cycles_total Rebalance evaluations run.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_rebalance_cycles_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_rebalance_cycles_total %d\n", m.rebalanceCycles.Load())

	_, _ = fmt.Fprintf(w, "# HELP momo_rebalance_failures_total Rebalance pushes that failed or were aborted.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_rebalance_failures_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_rebalance_failures_total %d\n", m.rebalanceFailures.Load())

	_, _ = fmt.Fprintf(w, "# HELP momo_audit_prune_runs_total Audit retention pruning passes run.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_audit_prune_runs_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_audit_prune_runs_total %d\n", m.auditPruneRuns.Load())

	_, _ = fmt.Fprintf(w, "# HELP momo_audit_pruned_entries_total Audit entries removed by retention pruning.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_audit_pruned_entries_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_audit_pruned_entries_total %d\n", m.auditPrunedTotal.Load())

	fmt.Fprintf(w, "# HELP momo_replication_total Total number of replication operations.\n")
	fmt.Fprintf(w, "# TYPE momo_replication_total counter\n")
	fmt.Fprintf(w, "momo_replication_total %d\n", m.replicationTotal.Load())

	_, _ = fmt.Fprintf(w, "# HELP momo_authorization_denials_total Requests refused by tenant authorization.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_authorization_denials_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_authorization_denials_total %d\n", m.authzDenials.Load())

	_, _ = fmt.Fprintf(w, "# HELP momo_tenant_quota_refusals_total Writes refused because a tenant quota was exceeded.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_tenant_quota_refusals_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_tenant_quota_refusals_total %d\n", m.quotaRefusals.Load())

	fmt.Fprintf(w, "# HELP momo_errors_total Total number of errors.\n")
	fmt.Fprintf(w, "# TYPE momo_errors_total counter\n")
	fmt.Fprintf(w, "momo_errors_total %d\n", m.errorsTotal.Load())

	fmt.Fprintf(w, "# HELP momo_bytes_uploaded_total Total bytes uploaded.\n")
	fmt.Fprintf(w, "# TYPE momo_bytes_uploaded_total counter\n")
	fmt.Fprintf(w, "momo_bytes_uploaded_total %d\n", m.bytesUploaded.Load())

	fmt.Fprintf(w, "# HELP momo_bytes_downloaded_total Total bytes downloaded.\n")
	fmt.Fprintf(w, "# TYPE momo_bytes_downloaded_total counter\n")
	fmt.Fprintf(w, "momo_bytes_downloaded_total %d\n", m.bytesDownloaded.Load())

	fmt.Fprintf(w, "# HELP momo_uptime_seconds Server uptime in seconds.\n")
	fmt.Fprintf(w, "# TYPE momo_uptime_seconds gauge\n")
	fmt.Fprintf(w, "momo_uptime_seconds %.2f\n", uptime)

	fmt.Fprintf(w, "# HELP momo_goroutines Current number of goroutines.\n")
	fmt.Fprintf(w, "# TYPE momo_goroutines gauge\n")
	fmt.Fprintf(w, "momo_goroutines %d\n", runtime.NumGoroutine())

	fmt.Fprintf(w, "# HELP momo_memory_alloc_bytes Allocated memory in bytes.\n")
	fmt.Fprintf(w, "# TYPE momo_memory_alloc_bytes gauge\n")
	fmt.Fprintf(w, "momo_memory_alloc_bytes %d\n", memStats.Alloc)

	fmt.Fprintf(w, "# HELP momo_memory_sys_bytes System memory in bytes.\n")
	fmt.Fprintf(w, "# TYPE momo_memory_sys_bytes gauge\n")
	fmt.Fprintf(w, "momo_memory_sys_bytes %d\n", memStats.Sys)

	fmt.Fprintf(w, "# HELP momo_gc_runs_total Total number of GC runs.\n")
	fmt.Fprintf(w, "# TYPE momo_gc_runs_total counter\n")
	fmt.Fprintf(w, "momo_gc_runs_total %d\n", memStats.NumGC)

	// R5 phase 2: replication + dedup/GC counters.
	fmt.Fprintf(w, "# HELP momo_replication_bytes_total Total bytes replicated.\n")
	fmt.Fprintf(w, "# TYPE momo_replication_bytes_total counter\n")
	fmt.Fprintf(w, "momo_replication_bytes_total %d\n", m.replicationBytes.Load())

	fmt.Fprintf(w, "# HELP momo_replication_failures_total Total replication forwarding failures.\n")
	fmt.Fprintf(w, "# TYPE momo_replication_failures_total counter\n")
	fmt.Fprintf(w, "momo_replication_failures_total %d\n", m.replicationFails.Load())

	fmt.Fprintf(w, "# HELP momo_dedup_hits_total Total content-addressable dedup hits.\n")
	fmt.Fprintf(w, "# TYPE momo_dedup_hits_total counter\n")
	fmt.Fprintf(w, "momo_dedup_hits_total %d\n", m.dedupHitsTotal.Load())

	m.writeReplicationClockSkewMetrics(w)
	m.writeStorageMetrics(w)
	m.writeRawSpaceMetrics(w)
	m.writePlacementMetrics(w)
	m.writeMetadataHintMetrics(w)
	m.writeConnectionCapacityMetrics(w)
	m.writeGossipTunablesMetrics(w)
	m.writeGossipHeartbeatMetrics(w)
	m.writePhiMetrics(w)
	m.writeAccessHeatMetrics(w)
	m.writePinMetrics(w)
	m.writeReadCacheMetrics(w)
	m.writeRecoveryQoSMetrics(w)
	m.writeAutoDrainMetrics(w)
	m.writeLoadRedirectMetrics(w)
	m.writeClusterMetrics(w)
	writeMultipartGauges(w)
	m.writeLatencyHistograms(w)

	fmt.Fprintf(w, "# HELP momo_build_info Build information.\n")
	fmt.Fprintf(w, "# TYPE momo_build_info gauge\n")
	fmt.Fprintf(w, "momo_build_info{hostname=\"%s\"} 1\n", m.hostname)
}

// writeReplicationClockSkewMetrics emits the replication-mode clock-skew guard
// telemetry (#1447). Source is intentionally not a Prometheus label: remote
// addresses are unbounded cardinality and stay in /health/detailed only.
func (m *MetricsCollector) writeReplicationClockSkewMetrics(w io.Writer) {
	var t ReplicationStateTelemetry
	if snap := m.replicationTelemetryNow(); snap != nil {
		t = *snap
	}
	_, _ = fmt.Fprintf(w, "# HELP momo_replication_clock_skew_seconds Max observed future skew on replication-mode updates.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_replication_clock_skew_seconds gauge\n")
	_, _ = fmt.Fprintf(w, "momo_replication_clock_skew_seconds %.6f\n", t.MaxObservedSkew.Seconds())

	_, _ = fmt.Fprintf(w, "# HELP momo_replication_clock_skew_refusals_total Replication-mode updates refused beyond the clock-skew guard.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_replication_clock_skew_refusals_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_replication_clock_skew_refusals_total %d\n", t.RefusalCount)

	_, _ = fmt.Fprintf(w, "# HELP momo_replication_clock_skew_last_refusal_timestamp_seconds Unix time of the last clock-skew refusal.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_replication_clock_skew_last_refusal_timestamp_seconds gauge\n")
	_, _ = fmt.Fprintf(w, "momo_replication_clock_skew_last_refusal_timestamp_seconds %.6f\n", float64(t.LastRefusalUnixNano)/1e9)
}

// metadataHintReplayLag returns the age in seconds of the oldest pending hint,
// or 0 when there are none or the timestamp is unavailable.
func metadataHintReplayLag(pending, oldestUnixNano int64) float64 {
	if pending <= 0 || oldestUnixNano <= 0 {
		return 0
	}
	if d := time.Since(time.Unix(0, oldestUnixNano)); d > 0 {
		return d.Seconds()
	}
	return 0
}

// writeMetadataHintMetrics emits pending-hint count and replay lag (#1446).
// Both series are label-free and emit zero when the provider is absent.
func (m *MetricsCollector) writeMetadataHintMetrics(w io.Writer) {
	var pending, oldest int64
	if p, ok := m.storageOverride.(metadataHintStatsProvider); ok && p != nil {
		var err error
		pending, oldest, err = p.MetadataHintStats()
		if err != nil {
			log.Printf("metrics: MetadataHintStats() failed: %v", err)
			pending, oldest = 0, 0
		}
	}
	_, _ = fmt.Fprintf(w, "# HELP momo_metadata_hints_pending Pending metadata hints awaiting replay.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_metadata_hints_pending gauge\n")
	_, _ = fmt.Fprintf(w, "momo_metadata_hints_pending %d\n", pending)

	_, _ = fmt.Fprintf(w, "# HELP momo_metadata_hint_replay_lag_seconds Age of the oldest pending metadata hint.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_metadata_hint_replay_lag_seconds gauge\n")
	_, _ = fmt.Fprintf(w, "momo_metadata_hint_replay_lag_seconds %.6f\n", metadataHintReplayLag(pending, oldest))
}

// writeConnectionCapacityMetrics emits admission capacity and basis gauges
// (#1448). Zero values render when no provider is installed.
func (m *MetricsCollector) writeConnectionCapacityMetrics(w io.Writer) {
	var c ConnectionCapacityInfo
	if snap := m.connectionCapacityNow(); snap != nil {
		c = *snap
	}
	_, _ = fmt.Fprintf(w, "# HELP momo_connection_capacity Admission connection capacity after clamps.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_connection_capacity gauge\n")
	_, _ = fmt.Fprintf(w, "momo_connection_capacity %d\n", c.Capacity)
	_, _ = fmt.Fprintf(w, "# HELP momo_connection_current_limit Current homeostatic admission limit.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_connection_current_limit gauge\n")
	_, _ = fmt.Fprintf(w, "momo_connection_current_limit %d\n", c.CurrentLimit)
	_, _ = fmt.Fprintf(w, "# HELP momo_connection_active Active admitted connections.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_connection_active gauge\n")
	_, _ = fmt.Fprintf(w, "momo_connection_active %d\n", c.Active)
	_, _ = fmt.Fprintf(w, "# HELP momo_connection_estimated_ram_bytes Estimated RAM per connection used by the capacity model.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_connection_estimated_ram_bytes gauge\n")
	_, _ = fmt.Fprintf(w, "momo_connection_estimated_ram_bytes %d\n", c.EstimatedPerConnRAMBytes)
}

// writeGossipTunablesMetrics emits the live gossip/SWIM tunables snapshot
// (#1449). Source stays in health JSON, not a metric label.
func (m *MetricsCollector) writeGossipTunablesMetrics(w io.Writer) {
	var t p2p.GossipTunables
	if snap := m.gossipTunablesNow(); snap != nil {
		t = *snap
	}
	_, _ = fmt.Fprintf(w, "# HELP momo_gossip_heartbeat_interval_seconds Active gossip heartbeat interval.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_gossip_heartbeat_interval_seconds gauge\n")
	_, _ = fmt.Fprintf(w, "momo_gossip_heartbeat_interval_seconds %.6f\n", t.HeartbeatInterval.Seconds())
	_, _ = fmt.Fprintf(w, "# HELP momo_gossip_suspicion_timeout_seconds Active gossip suspicion timeout base.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_gossip_suspicion_timeout_seconds gauge\n")
	_, _ = fmt.Fprintf(w, "momo_gossip_suspicion_timeout_seconds %.6f\n", t.SuspicionTimeout.Seconds())
	_, _ = fmt.Fprintf(w, "# HELP momo_gossip_ping_timeout_seconds Active gossip direct/indirect ping timeout.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_gossip_ping_timeout_seconds gauge\n")
	_, _ = fmt.Fprintf(w, "momo_gossip_ping_timeout_seconds %.6f\n", t.PingTimeout.Seconds())
	_, _ = fmt.Fprintf(w, "# HELP momo_gossip_fanout Active gossip fanout (0 = adaptive).\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_gossip_fanout gauge\n")
	_, _ = fmt.Fprintf(w, "momo_gossip_fanout %d\n", t.Fanout)
	_, _ = fmt.Fprintf(w, "# HELP momo_gossip_indirect_ping_count Active indirect ping helper count.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_gossip_indirect_ping_count gauge\n")
	_, _ = fmt.Fprintf(w, "momo_gossip_indirect_ping_count %d\n", t.IndirectPingCount)
	_, _ = fmt.Fprintf(w, "# HELP momo_gossip_tunables_version Gossip tunables snapshot version.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_gossip_tunables_version gauge\n")
	_, _ = fmt.Fprintf(w, "momo_gossip_tunables_version %d\n", t.Version)
}

// writePhiMetrics emits phi-accrual failure detector telemetry (#1459).
// Peer IDs are bounded by cluster size; no high-cardinality labels are added.
func (m *MetricsCollector) writePhiMetrics(w io.Writer) {
	var st p2p.PhiStatus
	enabled := 0
	if snap := m.phiStatusNow(); snap != nil && snap.Mode != "" && snap.Mode != p2p.PhiModeOff {
		st = *snap
		enabled = 1
	}
	_, _ = fmt.Fprintf(w, "# HELP momo_phi_enabled Whether phi-accrual failure detection is enabled.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_phi_enabled gauge\n")
	_, _ = fmt.Fprintf(w, "momo_phi_enabled %d\n", enabled)

	_, _ = fmt.Fprintf(w, "# HELP momo_phi_score Current phi suspicion score per peer.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_phi_score gauge\n")
	if enabled == 1 {
		ids := make([]int, 0, len(st.Scores))
		for id := range st.Scores {
			ids = append(ids, int(id))
		}
		sort.Ints(ids)
		for _, id := range ids {
			_, _ = fmt.Fprintf(w, "momo_phi_score{peer=\"%d\"} %.3f\n", id, st.Scores[int32(id)])
		}
	}

	_, _ = fmt.Fprintf(w, "# HELP momo_phi_threshold_crossings_total Phi threshold crossings.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_phi_threshold_crossings_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_phi_threshold_crossings_total %d\n", st.Crossings)

	_, _ = fmt.Fprintf(w, "# HELP momo_phi_suspicions_total Phi-triggered suspicion transitions.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_phi_suspicions_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_phi_suspicions_total %d\n", st.Suspicions)
}

// writeAccessHeatMetrics emits the bounded access-heat sketch telemetry
// (#1442). Zero values render when the store does not support the sketch.
func (m *MetricsCollector) writeAccessHeatMetrics(w io.Writer) {
	var st storage.AccessHeatStats
	if p, ok := m.storageOverride.(accessHeatStatsProvider); ok && p != nil {
		st = p.AccessHeatStats()
	}
	enabled := 0
	if st.Enabled {
		enabled = 1
	}
	_, _ = fmt.Fprintf(w, "# HELP momo_access_heat_enabled Whether bounded access-heat tracking is armed.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_access_heat_enabled gauge\n")
	_, _ = fmt.Fprintf(w, "momo_access_heat_enabled %d\n", enabled)
	_, _ = fmt.Fprintf(w, "# HELP momo_access_heat_buckets_used Non-empty access-heat buckets.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_access_heat_buckets_used gauge\n")
	_, _ = fmt.Fprintf(w, "momo_access_heat_buckets_used %d\n", st.BucketsUsed)
	_, _ = fmt.Fprintf(w, "# HELP momo_access_heat_observations_total Total read observations recorded.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_access_heat_observations_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_access_heat_observations_total %d\n", st.TotalObservations)
	_, _ = fmt.Fprintf(w, "# HELP momo_access_heat_evictions_hot_total Shed blobs with observed heat.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_access_heat_evictions_hot_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_access_heat_evictions_hot_total %d\n", st.EvictionsHot)
	_, _ = fmt.Fprintf(w, "# HELP momo_access_heat_evictions_fallback_total Shed blobs with no observed heat.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_access_heat_evictions_fallback_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_access_heat_evictions_fallback_total %d\n", st.EvictionsFallback)
}

// writeLoadRedirectMetrics emits #1451 load redirection counters. Zero values
// render when no status provider is installed.
func (m *MetricsCollector) writeLoadRedirectMetrics(w io.Writer) {
	st := LoadRedirectStatus{}
	if m.loadRedirectStatus != nil {
		st = m.loadRedirectStatus()
	}
	_, _ = fmt.Fprintf(w, "# HELP momo_load_redirect_attempts_total Read redirects attempted.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_load_redirect_attempts_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_load_redirect_attempts_total %d\n", st.Attempts)
	_, _ = fmt.Fprintf(w, "# HELP momo_load_redirect_successes_total Read redirects served by peer.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_load_redirect_successes_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_load_redirect_successes_total %d\n", st.Successes)
	_, _ = fmt.Fprintf(w, "# HELP momo_load_redirect_fallbacks_total Read redirects that fell back locally.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_load_redirect_fallbacks_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_load_redirect_fallbacks_total %d\n", st.Fallbacks)
	_, _ = fmt.Fprintf(w, "# HELP momo_load_redirect_rejections_total Read redirects declined by policy.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_load_redirect_rejections_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_load_redirect_rejections_total %d\n", st.Rejections)
	_, _ = fmt.Fprintf(w, "# HELP momo_load_redirect_cohesion_total Read redirects triggered by swarm cohesion.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_load_redirect_cohesion_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_load_redirect_cohesion_total %d\n", st.Cohesion)
}

// writeRecoveryQoSMetrics emits #1439 background scheduler telemetry.
func (m *MetricsCollector) writeRecoveryQoSMetrics(w io.Writer) {
	st := storage.RecoveryQoSStats{}
	if p, ok := m.storageOverride.(recoveryQoSStatsProvider); ok && p != nil {
		if q := p.RecoveryQoS(); q != nil {
			st = q.Stats()
		}
	}
	paused := 0
	if st.Paused {
		paused = 1
	}
	_, _ = fmt.Fprintf(w, "# HELP momo_recovery_qos_paused Background work paused under pressure.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_recovery_qos_paused gauge\n")
	_, _ = fmt.Fprintf(w, "momo_recovery_qos_paused %d\n", paused)
	_, _ = fmt.Fprintf(w, "# HELP momo_recovery_qos_throttled_total Background waits throttled.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_recovery_qos_throttled_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_recovery_qos_throttled_total %d\n", st.Throttled)
	_, _ = fmt.Fprintf(w, "# HELP momo_recovery_qos_waits_total Background scheduler waits.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_recovery_qos_waits_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_recovery_qos_waits_total %d\n", st.Waits)
	_, _ = fmt.Fprintf(w, "# HELP momo_recovery_qos_active Active background work slots.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_recovery_qos_active gauge\n")
	_, _ = fmt.Fprintf(w, "momo_recovery_qos_active %d\n", st.Active)
}

// writeAutoDrainMetrics emits #1450 self-drain counters and state.
func (m *MetricsCollector) writeAutoDrainMetrics(w io.Writer) {
	st := AutoDrainStatus{}
	if m.autoDrainStatus != nil {
		st = m.autoDrainStatus()
	}
	draining := 0
	if st.Draining {
		draining = 1
	}
	_, _ = fmt.Fprintf(w, "# HELP momo_auto_drain_triggers_total Self-drain triggers.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_auto_drain_triggers_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_auto_drain_triggers_total %d\n", st.Triggered)
	_, _ = fmt.Fprintf(w, "# HELP momo_auto_drain_completed_total Self-drains completed.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_auto_drain_completed_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_auto_drain_completed_total %d\n", st.Completed)
	_, _ = fmt.Fprintf(w, "# HELP momo_auto_drain_aborted_total Self-drains aborted safely.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_auto_drain_aborted_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_auto_drain_aborted_total %d\n", st.Aborted)
	_, _ = fmt.Fprintf(w, "# HELP momo_auto_drain_draining Current draining state (1 draining).\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_auto_drain_draining gauge\n")
	_, _ = fmt.Fprintf(w, "momo_auto_drain_draining %d\n", draining)
	_, _ = fmt.Fprintf(w, "# HELP momo_auto_drain_consecutive_unhealthy Consecutive unhealthy samples.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_auto_drain_consecutive_unhealthy gauge\n")
	_, _ = fmt.Fprintf(w, "momo_auto_drain_consecutive_unhealthy %d\n", st.ConsecutiveUnhealthy)
}

// writeReadCacheMetrics emits #1466 bounded read-cache telemetry.
func (m *MetricsCollector) writeReadCacheMetrics(w io.Writer) {
	st := storage.ReadCacheStats{}
	if p, ok := m.storageOverride.(readCacheStatsProvider); ok && p != nil {
		st = p.ReadCacheStats()
	}
	_, _ = fmt.Fprintf(w, "# HELP momo_read_cache_hits_total Verified read-cache hits.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_read_cache_hits_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_read_cache_hits_total %d\n", st.Hits)
	_, _ = fmt.Fprintf(w, "# HELP momo_read_cache_misses_total Read-cache misses.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_read_cache_misses_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_read_cache_misses_total %d\n", st.Misses)
	_, _ = fmt.Fprintf(w, "# HELP momo_read_cache_evictions_total Read-cache evictions.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_read_cache_evictions_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_read_cache_evictions_total %d\n", st.Evictions)
	_, _ = fmt.Fprintf(w, "# HELP momo_read_cache_entries Cached blobs.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_read_cache_entries gauge\n")
	_, _ = fmt.Fprintf(w, "momo_read_cache_entries %d\n", st.Entries)
	_, _ = fmt.Fprintf(w, "# HELP momo_read_cache_bytes Cached bytes.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_read_cache_bytes gauge\n")
	_, _ = fmt.Fprintf(w, "momo_read_cache_bytes %d\n", st.Bytes)
}

// writePlacementMetrics emits placement identity fingerprint mismatch gauge (#1438).
func (m *MetricsCollector) writePlacementMetrics(w io.Writer) {
	mismatch := 0
	if m.placementMismatch.Load() {
		mismatch = 1
	}
	if fp, _ := m.placementFingerprint.Load().(string); fp != "" {
		_, _ = fmt.Fprintf(w, "# HELP momo_placement_fingerprint_info Local placement fingerprint.\n")
		_, _ = fmt.Fprintf(w, "# TYPE momo_placement_fingerprint_info gauge\nmomo_placement_fingerprint_info{fingerprint=%q} 1\n", fp)
	}
	_, _ = fmt.Fprintf(w, "# HELP momo_placement_fingerprint_mismatch Placement fingerprint mismatch (1 mismatch).\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_placement_fingerprint_mismatch gauge\nmomo_placement_fingerprint_mismatch %d\n", mismatch)
}

// writeRawSpaceMetrics emits raw-backend used/free/fragmented/capacity bytes
// when the backend exposes raw space accounting (#1460).
func (m *MetricsCollector) writeRawSpaceMetrics(w io.Writer) {
	p, ok := m.storageOverride.(rawSpaceStatsProvider)
	if !ok || p == nil {
		return
	}
	used, free, fragmented, capacity, active := p.RawSpaceStats()
	if !active {
		return
	}
	_, _ = fmt.Fprintf(w, "# HELP momo_raw_used_bytes Raw backend live bytes.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_raw_used_bytes gauge\nmomo_raw_used_bytes %d\n", used)
	_, _ = fmt.Fprintf(w, "# HELP momo_raw_free_bytes Raw backend reusable free bytes.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_raw_free_bytes gauge\nmomo_raw_free_bytes %d\n", free)
	_, _ = fmt.Fprintf(w, "# HELP momo_raw_fragmented_bytes Raw backend fragmented free bytes.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_raw_fragmented_bytes gauge\nmomo_raw_fragmented_bytes %d\n", fragmented)
	_, _ = fmt.Fprintf(w, "# HELP momo_raw_capacity_bytes Raw backend capacity/watermark bytes.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_raw_capacity_bytes gauge\nmomo_raw_capacity_bytes %d\n", capacity)
}

// writeStorageMetrics emits R5 phase 2 storage/CAS gauges from the optional
// storageStatsProvider (scrape-time only, never hot-path).
func (m *MetricsCollector) writeStorageMetrics(w io.Writer) {
	ss := m.storageOverride
	// If no override, emit zero-value gauges so dashboards stay valid.
	if ss == nil {
		fmt.Fprintf(w, "# HELP momo_blob_count Number of unique blobs in the CAS store.\n")
		fmt.Fprintf(w, "# TYPE momo_blob_count gauge\n")
		fmt.Fprintf(w, "momo_blob_count 0\n")
		fmt.Fprintf(w, "# HELP momo_stored_bytes_total Total logical bytes stored.\n")
		fmt.Fprintf(w, "# TYPE momo_stored_bytes_total gauge\n")
		fmt.Fprintf(w, "momo_stored_bytes_total 0\n")
		fmt.Fprintf(w, "# HELP momo_cas_gc_runs_total Number of CAS GC sweeps.\n")
		fmt.Fprintf(w, "# TYPE momo_cas_gc_runs_total counter\n")
		fmt.Fprintf(w, "momo_cas_gc_runs_total %d\n", m.gcRunsTotal.Load())
		fmt.Fprintf(w, "# HELP momo_cas_gc_evicted_bytes Total bytes evicted by CAS GC.\n")
		fmt.Fprintf(w, "# TYPE momo_cas_gc_evicted_bytes counter\n")
		fmt.Fprintf(w, "momo_cas_gc_evicted_bytes %d\n", m.gcEvictedBytes.Load())
		fmt.Fprintf(w, "# HELP momo_disk_used_bytes Disk bytes used in the data dir.\n")
		fmt.Fprintf(w, "# TYPE momo_disk_used_bytes gauge\n")
		fmt.Fprintf(w, "momo_disk_used_bytes 0\n")
		fmt.Fprintf(w, "# HELP momo_disk_free_bytes Disk bytes free in the data dir.\n")
		fmt.Fprintf(w, "# TYPE momo_disk_free_bytes gauge\n")
		fmt.Fprintf(w, "momo_disk_free_bytes 0\n")
		return
	}

	blobCount, storedBytes, err := ss.Stats()
	if err != nil {
		log.Printf("metrics: storage Stats() failed: %v", err)
		blobCount, storedBytes = 0, 0
	}
	gcRuns, gcEvicted := ss.GCMetrics()
	m.gcRunsTotal.Store(gcRuns)
	m.gcEvictedBytes.Store(gcEvicted)

	fmt.Fprintf(w, "# HELP momo_blob_count Number of unique blobs in the CAS store.\n")
	fmt.Fprintf(w, "# TYPE momo_blob_count gauge\n")
	fmt.Fprintf(w, "momo_blob_count %d\n", blobCount)
	fmt.Fprintf(w, "# HELP momo_stored_bytes_total Total logical bytes stored.\n")
	fmt.Fprintf(w, "# TYPE momo_stored_bytes_total gauge\n")
	fmt.Fprintf(w, "momo_stored_bytes_total %d\n", storedBytes)
	fmt.Fprintf(w, "# HELP momo_cas_gc_runs_total Number of CAS GC sweeps.\n")
	fmt.Fprintf(w, "# TYPE momo_cas_gc_runs_total counter\n")
	fmt.Fprintf(w, "momo_cas_gc_runs_total %d\n", gcRuns)
	fmt.Fprintf(w, "# HELP momo_cas_gc_evicted_bytes Total bytes evicted by CAS GC.\n")
	fmt.Fprintf(w, "# TYPE momo_cas_gc_evicted_bytes counter\n")
	fmt.Fprintf(w, "momo_cas_gc_evicted_bytes %d\n", gcEvicted)

	var stat syscall.Statfs_t
	if err := syscall.Statfs(ss.DataDir(), &stat); err == nil {
		// blocks (Bavail/Bfree) * bsize = bytes; use Bavail for the "free" gauge.
		bsize := uint64(stat.Bsize)
		if bsize == 0 {
			bsize = 512
		}
		free := stat.Bavail * bsize
		total := stat.Blocks * bsize
		used := uint64(0)
		if total > free {
			used = total - free
		}
		fmt.Fprintf(w, "# HELP momo_disk_used_bytes Disk bytes used in the data dir.\n")
		fmt.Fprintf(w, "# TYPE momo_disk_used_bytes gauge\n")
		fmt.Fprintf(w, "momo_disk_used_bytes %d\n", used)
		fmt.Fprintf(w, "# HELP momo_disk_free_bytes Disk bytes free in the data dir.\n")
		fmt.Fprintf(w, "# TYPE momo_disk_free_bytes gauge\n")
		fmt.Fprintf(w, "momo_disk_free_bytes %d\n", free)
	} else {
		fmt.Fprintf(w, "# HELP momo_disk_used_bytes Disk bytes used in the data dir.\n")
		fmt.Fprintf(w, "# TYPE momo_disk_used_bytes gauge\n")
		fmt.Fprintf(w, "momo_disk_used_bytes 0\n")
		fmt.Fprintf(w, "# HELP momo_disk_free_bytes Disk bytes free in the data dir.\n")
		fmt.Fprintf(w, "# TYPE momo_disk_free_bytes gauge\n")
		fmt.Fprintf(w, "momo_disk_free_bytes 0\n")
	}
}

// writeClusterMetrics emits R5 phase 3 P2P/cluster gauges from the optional
// clusterStatsProvider (scrape-time only). When p2p is disabled the provider is
// nil and gauges are emitted as 0 per the spec's GIVEN p2p enabled contract.
func (m *MetricsCollector) writeClusterMetrics(w io.Writer) {
	cp := m.clusterOverride
	peers, alive, suspect, offline, latency, leases := 0, 0, 0, 0, 0.0, 0
	if cp != nil {
		peers = cp.PeerCount()
		alive = cp.PeerStateCount(peerStateAlive)
		suspect = cp.PeerStateCount(peerStateSuspect)
		offline = cp.PeerStateCount(peerStateOffline)
		latency = cp.AvgPingLatencySeconds()
		leases = cp.ActiveLeases()
	}
	queries, timeouts := uint64(0), uint64(0)
	if cp != nil {
		queries, timeouts = cp.ScatterCounters()
	}

	fmt.Fprintf(w, "# HELP momo_cluster_peers Number of known peers.\n")
	fmt.Fprintf(w, "# TYPE momo_cluster_peers gauge\n")
	fmt.Fprintf(w, "momo_cluster_peers %d\n", peers)
	if aMax, aMin, aSamples, aOK := metrics.AdaptiveGauges(); aOK {
		writeAdaptiveGauges(w, aMax, aMin, aSamples)
	}
	if scores, ok := replication_order.Scores(); ok {
		writeReplicationOrderGauges(w, scores)
	}
	fmt.Fprintf(w, "# HELP momo_swim_alive_count Number of ALIVE peers.\n")
	fmt.Fprintf(w, "# TYPE momo_swim_alive_count gauge\n")
	fmt.Fprintf(w, "momo_swim_alive_count %d\n", alive)
	fmt.Fprintf(w, "# HELP momo_swim_suspect_count Number of SUSPECT peers.\n")
	fmt.Fprintf(w, "# TYPE momo_swim_suspect_count gauge\n")
	fmt.Fprintf(w, "momo_swim_suspect_count %d\n", suspect)
	fmt.Fprintf(w, "# HELP momo_swim_offline_count Number of OFFLINE peers.\n")
	fmt.Fprintf(w, "# TYPE momo_swim_offline_count gauge\n")
	fmt.Fprintf(w, "momo_swim_offline_count %d\n", offline)
	fmt.Fprintf(w, "# HELP momo_swim_ping_latency_seconds Mean SWIM ping latency (EWMA RTT).\n")
	fmt.Fprintf(w, "# TYPE momo_swim_ping_latency_seconds gauge\n")
	fmt.Fprintf(w, "momo_swim_ping_latency_seconds %.7f\n", latency)
	fmt.Fprintf(w, "# HELP momo_leases_active Number of active leases held.\n")
	fmt.Fprintf(w, "# TYPE momo_leases_active gauge\n")
	fmt.Fprintf(w, "momo_leases_active %d\n", leases)
	fmt.Fprintf(w, "# HELP momo_scatter_queries_total Total scatter-gather queries.\n")
	fmt.Fprintf(w, "# TYPE momo_scatter_queries_total counter\n")
	fmt.Fprintf(w, "momo_scatter_queries_total %d\n", queries)
	fmt.Fprintf(w, "# HELP momo_scatter_timeout_total Total scatter-gather timeout expiries.\n")
	fmt.Fprintf(w, "# TYPE momo_scatter_timeout_total counter\n")
	fmt.Fprintf(w, "momo_scatter_timeout_total %d\n", timeouts)

	handoffs, quorumLoss := uint64(0), uint64(0)
	if cp != nil {
		handoffs, quorumLoss = cp.CoordinationCounters()
	}
	_, _ = fmt.Fprintf(w, "# HELP momo_coordination_handoffs_total Proactive lease resignations due to local unhealthiness.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_coordination_handoffs_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_coordination_handoffs_total %d\n", handoffs)
	_, _ = fmt.Fprintf(w, "# HELP momo_coordination_quorum_loss_total Times coordination was suspended because cluster quorum was lost.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_coordination_quorum_loss_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_coordination_quorum_loss_total %d\n", quorumLoss)
	contentions := uint64(0)
	if cp != nil {
		contentions = cp.LeaseContentions()
	}
	_, _ = fmt.Fprintf(w, "# HELP momo_lease_contentions_total Lease requests denied because another holder still owned the key.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_lease_contentions_total counter\n")
	_, _ = fmt.Fprintf(w, "momo_lease_contentions_total %d\n", contentions)

	// R11 (#1261): peer load as published over gossip. Absent until a report
	// arrives, which is why the samples are emitted per peer rather than as a
	// zero-valued total.
	if cp != nil {
		_, _ = fmt.Fprintf(w, "# HELP momo_peer_disk_used_percent Peer data-disk utilisation as last reported.\n")
		_, _ = fmt.Fprintf(w, "# TYPE momo_peer_disk_used_percent gauge\n")
		for _, load := range cp.PeerLoads() {
			_, _ = fmt.Fprintf(w, "momo_peer_disk_used_percent{peer=\"%d\"} %d\n", load.PeerID, load.DiskUsedPercent)
		}
		_, _ = fmt.Fprintf(w, "# HELP momo_peer_inflight_requests Peer in-flight requests as last reported.\n")
		_, _ = fmt.Fprintf(w, "# TYPE momo_peer_inflight_requests gauge\n")
		for _, load := range cp.PeerLoads() {
			_, _ = fmt.Fprintf(w, "momo_peer_inflight_requests{peer=\"%d\"} %d\n", load.PeerID, load.InflightRequests)
		}
	}
}

// writeLatencyHistograms emits R5 phase 4 opt-in histograms as Prometheus
// summarize format when enabled; otherwise emits documented-empty samples.
func (m *MetricsCollector) writeLatencyHistograms(w io.Writer) {
	enabled := m.histogramsEnabled.Load()
	if !enabled {
		fmt.Fprintf(w, "# HELP momo_request_latency_seconds Request latency by operation (opt-in).\n")
		fmt.Fprintf(w, "# TYPE momo_request_latency_seconds histogram\n")
		fmt.Fprintf(w, "momo_request_latency_seconds_bucket{operation=\"upload\",le=\"+Inf\"} 0\n")
		fmt.Fprintf(w, "momo_request_latency_seconds_count{operation=\"upload\"} 0\n")
		fmt.Fprintf(w, "momo_request_latency_seconds_sum{operation=\"upload\"} 0\n")
		fmt.Fprintf(w, "# HELP momo_replication_latency_seconds Replication latency (opt-in).\n")
		fmt.Fprintf(w, "# TYPE momo_replication_latency_seconds histogram\n")
		fmt.Fprintf(w, "momo_replication_latency_seconds_bucket{le=\"+Inf\"} 0\n")
		fmt.Fprintf(w, "momo_replication_latency_seconds_count 0\n")
		fmt.Fprintf(w, "momo_replication_latency_seconds_sum 0\n")
		return
	}

	fmt.Fprintf(w, "# HELP momo_request_latency_seconds Request latency by operation.\n")
	fmt.Fprintf(w, "# TYPE momo_request_latency_seconds histogram\n")
	// Aggregate operations: all request buckets share the combined count/sum;
	// the operation tag is present on the sample for dashboard filtering.
	for _, op := range []string{"upload", "download", "delete", "list"} {
		buckets, count, sum := m.requestLatency.samples()
		for i, le := range histogramBucketsSeconds {
			fmt.Fprintf(w, "momo_request_latency_seconds_bucket{operation=\"%s\",le=\"%g\"} %d\n", op, le, buckets[i])
		}
		fmt.Fprintf(w, "momo_request_latency_seconds_bucket{operation=\"%s\",le=\"+Inf\"} %d\n", op, count)
		fmt.Fprintf(w, "momo_request_latency_seconds_sum{operation=\"%s\"} %g\n", op, sum)
		fmt.Fprintf(w, "momo_request_latency_seconds_count{operation=\"%s\"} %d\n", op, count)
	}

	fmt.Fprintf(w, "# HELP momo_replication_latency_seconds Replication latency.\n")
	fmt.Fprintf(w, "# TYPE momo_replication_latency_seconds histogram\n")
	buckets, count, sum := m.replicationLat.samples()
	for i, le := range histogramBucketsSeconds {
		fmt.Fprintf(w, "momo_replication_latency_seconds_bucket{le=\"%g\"} %d\n", le, buckets[i])
	}
	fmt.Fprintf(w, "momo_replication_latency_seconds_bucket{le=\"+Inf\"} %d\n", count)
	fmt.Fprintf(w, "momo_replication_latency_seconds_sum %g\n", sum)
	fmt.Fprintf(w, "momo_replication_latency_seconds_count %d\n", count)
}

func (m *MetricsCollector) handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(headerContentType, "text/plain; version=0.0.4; charset=utf-8")
	m.writeMetrics(w)
}

// ScrubHealth reports the latest scrub status in /health/detailed.
type ScrubHealth struct {
	Running    bool   `json:"running"`
	LastRun    int64  `json:"last_run_unix_nano"`
	ErrorCount uint64 `json:"error_count"`
}

// DetailedHealthResponse is the JSON body returned by /health/detailed.
type DetailedHealthResponse struct {
	NodeID                  int         `json:"node_id"`
	UptimeSeconds           float64     `json:"uptime_seconds"`
	State                   string      `json:"state"`
	DiskUsedBytes           uint64      `json:"disk_used_bytes"`
	DiskFreeBytes           uint64      `json:"disk_free_bytes"`
	DiskPercentUsed         float64     `json:"disk_percent_used"`
	PeersAlive              int         `json:"peers_alive"`
	PeersSuspect            int         `json:"peers_suspect"`
	PeersOffline            int         `json:"peers_offline"`
	ReplicationMode         string      `json:"replication_mode"`
	PendingReplicationCount int         `json:"pending_replication_count"`
	ScrubStatus             ScrubHealth `json:"scrub_status"`
	LeasesActive            int         `json:"leases_active"`
	ScatterQueriesPending   uint64      `json:"scatter_queries_pending"`
	// LearnedState is omitted when no provider is installed (#1287).
	LearnedState *LearnedState `json:"learned_state,omitempty"`
	// ReplicationClockSkew is omitted when no provider is installed (#1447).
	ReplicationClockSkew *ReplicationClockSkewHealth `json:"replication_clock_skew,omitempty"`
	// MetadataHints is omitted when the storage provider lacks MetadataHintStats (#1446).
	MetadataHints *MetadataHintsHealth `json:"metadata_hints,omitempty"`
	// ConnectionCapacity is omitted when no admission provider is installed (#1448).
	ConnectionCapacity *ConnectionCapacityInfo `json:"connection_capacity,omitempty"`
	// GossipTunables is omitted when no gossip tunables provider is installed (#1449).
	GossipTunables *GossipTunablesHealth `json:"gossip_tunables,omitempty"`
	// PhiFailureDetector is omitted when phi detection is disabled (#1459).
	PhiFailureDetector *PhiFailureDetectorHealth `json:"phi_failure_detector,omitempty"`
	// AccessHeat is omitted when the storage provider lacks AccessHeatStats (#1442).
	AccessHeat *AccessHeatHealth `json:"access_heat,omitempty"`
	// Pins is omitted when the storage provider lacks PinStats (#1577).
	Pins *PinsHealth `json:"pins,omitempty"`
	// LoadRedirect is omitted when load redirection is not configured (#1451).
	LoadRedirect *LoadRedirectHealth `json:"load_redirect,omitempty"`
	// ReadCache is omitted when the read cache is not armed (#1466).
	ReadCache *ReadCacheHealth `json:"read_cache,omitempty"`
	// AutoDrain is omitted when self-drain is not enabled (#1450).
	AutoDrain *AutoDrainHealth `json:"auto_drain,omitempty"`
	// RecoveryQoS is omitted when the background scheduler is disabled (#1439).
	RecoveryQoS *storage.RecoveryQoSStats `json:"recovery_qos,omitempty"`
	Placement   *PlacementHealth          `json:"placement,omitempty"`
}

// detailedHealthHandler returns a JSON response with detailed cluster health information.
// This includes node state, disk usage, peer health, replication status, and scrub status.
func (m *MetricsCollector) detailedHealthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(headerContentType, "application/json")
	resp := m.buildDetailedHealthResponse()
	_ = json.NewEncoder(w).Encode(resp)
}

func (m *MetricsCollector) buildDetailedHealthResponse() DetailedHealthResponse {
	diskUsed, diskFree, diskPct := m.healthDiskUsage()
	peersAlive, peersSuspect, peersOffline, repMode, pendingRep, scatterPending := m.healthClusterStatus()
	scrubRunning, scrubLastRun, scrubErrors := m.healthScrubStatus()
	_ = m.healthActiveLeases()
	return DetailedHealthResponse{
		NodeID:                  0, // Will be filled by server
		UptimeSeconds:           time.Since(m.startTime).Seconds(),
		State:                   healthState(diskFree, diskPct, peersSuspect),
		DiskUsedBytes:           diskUsed,
		DiskFreeBytes:           diskFree,
		DiskPercentUsed:         diskPct,
		PeersAlive:              peersAlive,
		PeersSuspect:            peersSuspect,
		PeersOffline:            peersOffline,
		ReplicationMode:         repMode,
		LearnedState:            m.learnedStateNow(),
		ReplicationClockSkew:    m.healthClockSkew(),
		MetadataHints:           m.healthMetadataHints(),
		ConnectionCapacity:      m.connectionCapacityNow(),
		GossipTunables:          m.healthGossipTunables(),
		PhiFailureDetector:      m.healthPhi(),
		AccessHeat:              m.healthAccessHeat(),
		Pins:                    m.healthPins(),
		LoadRedirect:            m.healthLoadRedirect(),
		ReadCache:               m.healthReadCache(),
		AutoDrain:               m.healthAutoDrain(),
		RecoveryQoS:             m.healthRecoveryQoS(),
		Placement:               m.healthPlacement(),
		PendingReplicationCount: pendingRep,
		ScrubStatus: ScrubHealth{
			Running:    scrubRunning,
			LastRun:    scrubLastRun,
			ErrorCount: scrubErrors,
		},
		LeasesActive:          0,
		ScatterQueriesPending: scatterPending,
	}
}

func (m *MetricsCollector) healthDiskUsage() (uint64, uint64, float64) {
	diskUsed, diskFree, diskPct := uint64(0), uint64(0), 0.0
	if m.storageOverride != nil {
		if used, free, err := m.storageOverride.GetDiskUsage(); err == nil {
			diskUsed = used
			diskFree = free
			if diskUsed+diskFree > 0 {
				diskPct = float64(diskUsed) / float64(diskUsed+diskFree) * 100
			}
		}
	}
	return diskUsed, diskFree, diskPct
}

func (m *MetricsCollector) healthClusterStatus() (alive, suspect, offline int, repMode string, pendingRep int, scatterPending uint64) {
	if m.clusterOverride == nil {
		return 0, 0, 0, "unknown", 0, 0
	}
	alive = m.clusterOverride.PeerStateCount(0)
	suspect = m.clusterOverride.PeerStateCount(1)
	offline = m.clusterOverride.PeerStateCount(2)
	repMode = "unknown"
	if rp, ok := m.clusterOverride.(interface{ GetReplicationStatus() (string, int) }); ok {
		repMode, pendingRep = rp.GetReplicationStatus()
	}
	if sq, ok := m.clusterOverride.(interface{ ScatterCounters() (uint64, uint64) }); ok {
		_, scatterPending = sq.ScatterCounters()
	}
	return alive, suspect, offline, repMode, pendingRep, scatterPending
}

func (m *MetricsCollector) healthScrubStatus() (bool, int64, uint64) {
	if m.storageOverride == nil {
		return false, 0, 0
	}
	return m.storageOverride.ScrubStatus()
}

func (m *MetricsCollector) healthActiveLeases() int {
	if m.storageOverride == nil {
		return 0
	}
	if ls, ok := m.storageOverride.(interface{ ActiveLeases() int }); ok {
		return ls.ActiveLeases()
	}
	return 0
}

func healthState(diskFree uint64, diskPct float64, peersSuspect int) string {
	if diskFree == 0 || diskPct >= 99.0 {
		return "critical"
	}
	if peersSuspect > 0 || diskPct > 90.0 {
		return "degraded"
	}
	return "healthy"
}

func (m *MetricsCollector) healthClockSkew() *ReplicationClockSkewHealth {
	tp := m.replicationTelemetryNow()
	if tp == nil {
		return nil
	}
	return &ReplicationClockSkewHealth{
		MaxObservedSkewSeconds: tp.MaxObservedSkew.Seconds(),
		RefusalCount:           tp.RefusalCount,
		LastRefusalUnixNano:    tp.LastRefusalUnixNano,
		LastRefusalSource:      sanitizeRefusalSource(tp.LastRefusalSource),
	}
}

func (m *MetricsCollector) healthMetadataHints() *MetadataHintsHealth {
	hp, ok := m.storageOverride.(metadataHintStatsProvider)
	if !ok || hp == nil {
		return nil
	}
	pendingHints, oldestHint, err := hp.MetadataHintStats()
	if err != nil {
		log.Printf("metrics: MetadataHintStats() failed: %v", err)
		pendingHints, oldestHint = 0, 0
	}
	return &MetadataHintsHealth{
		Pending:          pendingHints,
		OldestUnixNano:   oldestHint,
		ReplayLagSeconds: metadataHintReplayLag(pendingHints, oldestHint),
	}
}

func (m *MetricsCollector) healthGossipTunables() *GossipTunablesHealth {
	tp := m.gossipTunablesNow()
	if tp == nil {
		return nil
	}
	return &GossipTunablesHealth{
		HeartbeatIntervalMs: tp.HeartbeatInterval.Milliseconds(),
		SuspicionTimeoutMs:  tp.SuspicionTimeout.Milliseconds(),
		PingTimeoutMs:       tp.PingTimeout.Milliseconds(),
		Fanout:              tp.Fanout,
		IndirectPingCount:   tp.IndirectPingCount,
		Version:             tp.Version,
		Source:              tp.Source,
	}
}

func (m *MetricsCollector) healthPlacement() *PlacementHealth {
	fp, _ := m.placementFingerprint.Load().(string)
	if fp == "" {
		return nil
	}
	return &PlacementHealth{Fingerprint: fp, Mismatch: m.placementMismatch.Load()}
}

func (m *MetricsCollector) healthRecoveryQoS() *storage.RecoveryQoSStats {
	p, ok := m.storageOverride.(recoveryQoSStatsProvider)
	if !ok || p == nil {
		return nil
	}
	q := p.RecoveryQoS()
	if q == nil {
		return nil
	}
	st := q.Stats()
	return &st
}

func (m *MetricsCollector) healthAutoDrain() *AutoDrainHealth {
	if m.autoDrainStatus == nil {
		return nil
	}
	st := m.autoDrainStatus()
	if !st.Enabled {
		return nil
	}
	return &AutoDrainHealth{
		Enabled: true, Draining: st.Draining, Triggered: st.Triggered,
		Completed: st.Completed, Aborted: st.Aborted,
		ConsecutiveUnhealthy: st.ConsecutiveUnhealthy, LastReason: st.LastReason,
		DiskPercent: st.DiskPercent, MemoryPercent: st.MemoryPercent,
		Goroutines: st.Goroutines, ReadLatencyMs: st.ReadLatencyMs,
	}
}

func (m *MetricsCollector) healthReadCache() *ReadCacheHealth {
	rp, ok := m.storageOverride.(readCacheStatsProvider)
	if !ok || rp == nil {
		return nil
	}
	st := rp.ReadCacheStats()
	if !st.Enabled {
		return nil
	}
	return &ReadCacheHealth{
		Enabled: true, Entries: st.Entries, Bytes: st.Bytes, MaxBytes: st.MaxBytes,
		TTLSeconds: st.TTLSeconds, Hits: st.Hits, Misses: st.Misses,
		Evictions: st.Evictions, Expirations: st.Expirations,
	}
}

func (m *MetricsCollector) healthLoadRedirect() *LoadRedirectHealth {
	if m.loadRedirectStatus == nil {
		return nil
	}
	st := m.loadRedirectStatus()
	return &LoadRedirectHealth{
		Enabled:          st.Enabled,
		Attempts:         st.Attempts,
		Successes:        st.Successes,
		Fallbacks:        st.Fallbacks,
		Rejections:       st.Rejections,
		Cohesion:         st.Cohesion,
		CooldownSeconds:  st.CooldownSeconds,
		CohesionRatio:    st.CohesionRatio,
		CohesionMinPeers: st.CohesionMinPeers,
	}
}

func (m *MetricsCollector) healthAccessHeat() *AccessHeatHealth {
	hp, ok := m.storageOverride.(accessHeatStatsProvider)
	if !ok || hp == nil {
		return nil
	}
	st := hp.AccessHeatStats()
	return &AccessHeatHealth{
		Enabled:           st.Enabled,
		BucketCapacity:    st.BucketCapacity,
		BucketsUsed:       st.BucketsUsed,
		TotalObservations: st.TotalObservations,
		EvictionsHot:      st.EvictionsHot,
		EvictionsFallback: st.EvictionsFallback,
	}
}

// PinsHealth is the /health/detailed GC-pin telemetry block (#1577).
type PinsHealth struct {
	Active int `json:"active"`
}

// writePinMetrics emits the active GC pin gauge (#1577).
func (m *MetricsCollector) writePinMetrics(w io.Writer) {
	active := 0
	if p, ok := m.storageOverride.(pinStatsProvider); ok && p != nil {
		if n, err := p.PinStats(); err == nil {
			active = n
		}
	}
	_, _ = fmt.Fprintf(w, "# HELP momo_pins_active Active GC pins.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_pins_active gauge\n")
	_, _ = fmt.Fprintf(w, "momo_pins_active %d\n", active)
}

// healthPins returns the GC-pin health block, or nil without a provider.
func (m *MetricsCollector) healthPins() *PinsHealth {
	hp, ok := m.storageOverride.(pinStatsProvider)
	if !ok || hp == nil {
		return nil
	}
	active, err := hp.PinStats()
	if err != nil {
		return nil
	}
	return &PinsHealth{Active: active}
}

func (m *MetricsCollector) healthPhi() *PhiFailureDetectorHealth {
	st := m.phiStatusNow()
	if st == nil || st.Mode == "" || st.Mode == p2p.PhiModeOff {
		return nil
	}
	scores := make(map[string]float64, len(st.Scores))
	for id, score := range st.Scores {
		scores[strconv.Itoa(int(id))] = score
	}
	return &PhiFailureDetectorHealth{
		Mode:               st.Mode,
		WindowSize:         st.WindowSize,
		MinSamples:         st.MinSamples,
		Threshold:          st.Threshold,
		Scores:             scores,
		ThresholdCrossings: st.Crossings,
		Suspicions:         st.Suspicions,
	}
}

// StartMetricsServer starts an HTTP server exposing Prometheus metrics on the given
// host and port (empty host binds all interfaces). It runs in a background goroutine
// and returns immediately. The server is shut down when the provided context is canceled.
// requireAdmin gates a read-only admin endpoint: open when no token is
// configured (backward compatible), bearer-protected otherwise.
func requireAdmin(h http.HandlerFunc, adminToken string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if adminToken != "" && !bearerAuthorized(r, adminToken) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		h(w, r)
	}
}

// requireMutationAuth gates a mutating endpoint: a configured token is
// mandatory, and without one the request is refused unless the listener is
// bound to loopback. Never leaves an off-loopback mutation path open.
func requireMutationAuth(h http.HandlerFunc, adminToken, host string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if adminToken != "" {
			if !bearerAuthorized(r, adminToken) {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			h(w, r)
			return
		}
		if !isLoopbackHost(host) {
			http.Error(w, "Forbidden: configure [metrics] admin_token to enable this endpoint on a non-loopback bind", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost && !loopbackMutationCSRFOk(r) {
			http.Error(w, "Forbidden: cross-site or non-JSON admin mutation rejected", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

// loopbackMutationCSRFOk blocks browser cross-site simple requests to tokenless
// loopback mutation endpoints: require JSON content type and reject cross-site
// Origin/Sec-Fetch-Site (#1537).
func loopbackMutationCSRFOk(r *http.Request) bool {
	ct, _, err := mime.ParseMediaType(r.Header.Get(headerContentType))
	if err != nil || ct != "application/json" {
		return false
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, perr := url.Parse(origin)
		if perr != nil || !isLoopbackHost(u.Hostname()) {
			return false
		}
	}
	return true
}

// bearerAuthorized compares the request's bearer token in constant time. The
// presented value is never logged.
func bearerAuthorized(r *http.Request, token string) bool {
	const prefix = "Bearer "
	auth := r.Header.Get("Authorization")
	if len(auth) <= len(prefix) || !strings.EqualFold(auth[:len(prefix)], prefix) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(auth[len(prefix):]), []byte(token)) == 1
}

// isLoopbackHost reports whether a bind host only accepts local connections.
// An empty host means "all interfaces" and is therefore not loopback.
func isLoopbackHost(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" || h == "0.0.0.0" || h == "::" || h == "[::]" {
		return false
	}
	if strings.EqualFold(h, "localhost") {
		return true
	}
	if ip := net.ParseIP(strings.Trim(h, "[]")); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// learnedStateNow renders the learned-state block, tolerating a panicking
// provider (Rule 37): health reporting must never take the daemon down.
func (m *MetricsCollector) learnedStateNow() (ls *LearnedState) {
	if m.learnedState == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			log.Printf("CRITICAL: Panic recovered in learned-state provider: %v (errno=%d)", r, syscall.EIO)
			ls = nil
		}
	}()
	return m.learnedState()
}

// reloadTunablesEndpoint builds the POST /reload-tunables handler (#1449).
// Kept out of StartMetricsServer to keep its cognitive complexity bounded.
func reloadTunablesEndpoint(collector *MetricsCollector) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		fn := collector.reloadTunablesNow()
		if fn == nil {
			http.Error(w, "Tunables reload is not enabled", http.StatusNotFound)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 4097))
		if err != nil {
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}
		if len(body) > 4096 {
			http.Error(w, "Tunables payload too large", http.StatusBadRequest)
			return
		}
		if err := fn(body); err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, syscall.EINVAL) {
				status = http.StatusBadRequest
			}
			http.Error(w, "Tunables reload failed: "+common.SanitizeLog(err.Error()), status)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("Tunables reloaded\n"))
	}
}

func StartMetricsServer(ctx context.Context, host string, port int, collector *MetricsCollector, reloadFn func() error, adminToken string) {
	if port <= 0 {
		return
	}

	mux := http.NewServeMux()
	// /health is always open: orchestrators must be able to probe liveness.
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})
	mux.HandleFunc("/metrics", requireAdmin(collector.handler, adminToken))
	mux.HandleFunc("/health/detailed", requireAdmin(collector.detailedHealthHandler, adminToken))
	if reloadFn != nil {
		reload := func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			if err := reloadFn(); err != nil {
				// A failed reload must not look like a successful one: the
				// previous code discarded the error and always answered 200.
				http.Error(w, "Secrets reload failed: "+common.SanitizeLog(err.Error()), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("Secrets reloaded\n"))
		}
		// Mutating endpoint: with no token configured it is only served on a
		// loopback bind, so an exposed listener can never mutate key material.
		mux.HandleFunc("/reload-secrets", requireMutationAuth(reload, adminToken, host))
	}

	// P2P gossip/SWIM runtime tunables reload (#1449). Always registered so a
	// daemon that starts without P2P returns 404 (disabled) rather than 403/500;
	// bounded body, protected like /reload-secrets.
	mux.HandleFunc("/reload-tunables", requireMutationAuth(reloadTunablesEndpoint(collector), adminToken, host))

	addr := net.JoinHostPort(host, strconv.Itoa(port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Printf("Failed to start metrics server on port %d: %v", port, err)
		return
	}

	// 🛡️ Sentinel (Rule 24): bound every phase so a slow or idle client cannot
	// hold a connection open indefinitely (Slowloris / resource exhaustion).
	srv := &http.Server{
		Handler:           securityHeadersMiddleware(mux),
		ReadTimeout:       5 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		defer common.RecoverClose("metrics server serve", srv)
		log.Printf("Prometheus metrics server listening on :%d/metrics", port)
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("Metrics server error: %v", err)
		}
	}()

	go func() {
		defer common.RecoverClose("metrics server shutdown", srv)
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
}

// writeAdaptiveGauges emits the learned threshold gauges. Write errors are
// ignored deliberately: the scrape response is already streaming, and the
// handler cannot retry a partially written body.
// writeMultipartGauges emits the S3 multipart footprint (issue #1369): how many
// uploads are open on this node and how many bytes their spooled parts hold.
// Emitted even at zero so a dashboard can tell "none" from "not reported".
func writeMultipartGauges(w io.Writer) {
	active, spillBytes := transport.MultipartStats()
	_, _ = fmt.Fprintf(w, "# HELP momo_multipart_uploads_active Open S3 multipart uploads on this node.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_multipart_uploads_active gauge\n")
	_, _ = fmt.Fprintf(w, "momo_multipart_uploads_active %d\n", active)
	_, _ = fmt.Fprintf(w, "# HELP momo_multipart_spill_bytes Bytes held by the spooled parts of open multipart uploads.\n")
	_, _ = fmt.Fprintf(w, "# TYPE momo_multipart_spill_bytes gauge\n")
	_, _ = fmt.Fprintf(w, "momo_multipart_spill_bytes %d\n", spillBytes)
}

func writeAdaptiveGauges(w io.Writer, upper, lower float64, samples int) {
	fmt.Fprintf(w, "# HELP momo_adaptive_max_threshold Learned upper utilisation threshold (percent).\n")       //nolint:errcheck
	fmt.Fprintf(w, "# TYPE momo_adaptive_max_threshold gauge\n")                                                //nolint:errcheck
	fmt.Fprintf(w, "momo_adaptive_max_threshold %.0f\n", upper)                                                 //nolint:errcheck
	fmt.Fprintf(w, "# HELP momo_adaptive_min_threshold Learned lower utilisation threshold (percent).\n")       //nolint:errcheck
	fmt.Fprintf(w, "# TYPE momo_adaptive_min_threshold gauge\n")                                                //nolint:errcheck
	fmt.Fprintf(w, "momo_adaptive_min_threshold %.0f\n", lower)                                                 //nolint:errcheck
	fmt.Fprintf(w, "# HELP momo_adaptive_threshold_samples Observations collected by the threshold learner.\n") //nolint:errcheck
	fmt.Fprintf(w, "# TYPE momo_adaptive_threshold_samples gauge\n")                                            //nolint:errcheck
	fmt.Fprintf(w, "momo_adaptive_threshold_samples %d\n", samples)                                             //nolint:errcheck
}

// writeReplicationOrderGauges emits the self-tuning replication-order scores
// (#1146). One series per tracked mode, labelled by mode id.
func writeReplicationOrderGauges(w io.Writer, scores []replication_order.ModeScore) {
	fmt.Fprintf(w, "# HELP momo_replication_mode_score Composite ranking score per replication mode.\n")  //nolint:errcheck
	fmt.Fprintf(w, "# TYPE momo_replication_mode_score gauge\n")                                          //nolint:errcheck
	fmt.Fprintf(w, "# HELP momo_replication_mode_samples Observations collected per replication mode.\n") //nolint:errcheck
	fmt.Fprintf(w, "# TYPE momo_replication_mode_samples gauge\n")                                        //nolint:errcheck
	fmt.Fprintf(w, "# HELP momo_replication_mode_latency_ns EWMA latency per replication mode.\n")        //nolint:errcheck
	fmt.Fprintf(w, "# TYPE momo_replication_mode_latency_ns gauge\n")                                     //nolint:errcheck
	fmt.Fprintf(w, "# HELP momo_replication_mode_throughput_bps EWMA throughput per replication mode.\n") //nolint:errcheck
	fmt.Fprintf(w, "# TYPE momo_replication_mode_throughput_bps gauge\n")                                 //nolint:errcheck
	fmt.Fprintf(w, "# HELP momo_replication_mode_error_rate EWMA failure rate per replication mode.\n")   //nolint:errcheck
	fmt.Fprintf(w, "# TYPE momo_replication_mode_error_rate gauge\n")                                     //nolint:errcheck
	fmt.Fprintf(w, "# HELP momo_replication_mode_success_rate EWMA success rate per replication mode.\n") //nolint:errcheck
	fmt.Fprintf(w, "# TYPE momo_replication_mode_success_rate gauge\n")                                   //nolint:errcheck
	for _, sc := range scores {
		fmt.Fprintf(w, "momo_replication_mode_score{mode=\"%d\"} %.4f\n", sc.Mode, sc.Score)               //nolint:errcheck
		fmt.Fprintf(w, "momo_replication_mode_samples{mode=\"%d\"} %d\n", sc.Mode, sc.Samples)             //nolint:errcheck
		fmt.Fprintf(w, "momo_replication_mode_latency_ns{mode=\"%d\"} %d\n", sc.Mode, sc.LatencyNs)        //nolint:errcheck
		fmt.Fprintf(w, "momo_replication_mode_throughput_bps{mode=\"%d\"} %.4f\n", sc.Mode, sc.Throughput) //nolint:errcheck
		fmt.Fprintf(w, "momo_replication_mode_error_rate{mode=\"%d\"} %.4f\n", sc.Mode, sc.ErrorRate)      //nolint:errcheck
		fmt.Fprintf(w, "momo_replication_mode_success_rate{mode=\"%d\"} %.4f\n", sc.Mode, sc.SuccessRate)  //nolint:errcheck
	}
	if mode, ok := replication_order.ActiveMode(); ok {
		fmt.Fprintf(w, "# HELP momo_replication_mode_active Currently applied replication mode.\n") //nolint:errcheck
		fmt.Fprintf(w, "# TYPE momo_replication_mode_active gauge\n")                               //nolint:errcheck
		fmt.Fprintf(w, "momo_replication_mode_active{mode=\"%d\"} 1\n", mode)                       //nolint:errcheck
	}
	if order, ok := replication_order.ActiveOrder(); ok {
		fmt.Fprintf(w, "# HELP momo_replication_mode_rank Rank of each replication mode.\n") //nolint:errcheck
		fmt.Fprintf(w, "# TYPE momo_replication_mode_rank gauge\n")                          //nolint:errcheck
		for rank, mode := range order {
			fmt.Fprintf(w, "momo_replication_mode_rank{mode=\"%d\"} %d\n", mode, rank) //nolint:errcheck
		}
	}
	fmt.Fprintf(w, "# HELP momo_replication_mode_switches_total Replication mode switches applied.\n")          //nolint:errcheck
	fmt.Fprintf(w, "# TYPE momo_replication_mode_switches_total counter\n")                                     //nolint:errcheck
	fmt.Fprintf(w, "momo_replication_mode_switches_total %d\n", replication_order.ModeSwitchesTotal())          //nolint:errcheck
	fmt.Fprintf(w, "# HELP momo_replication_order_changes_total Dynamic replication order changes accepted.\n") //nolint:errcheck
	fmt.Fprintf(w, "# TYPE momo_replication_order_changes_total counter\n")                                     //nolint:errcheck
	fmt.Fprintf(w, "momo_replication_order_changes_total %d\n", replication_order.OrderChangesTotal())          //nolint:errcheck
}
