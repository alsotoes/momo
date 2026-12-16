// Package metrics provides the metrics collection and analysis functionality for the momo application.
package metrics

import (
	"context"
	"log"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/replication_order"
	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/mem"
)

// ControllerElector reports whether this node currently holds the coordination
// lease for the polymorphic replication-mode controller (#1144). When no
// elector is installed the legacy rule applies: only node 0 controls the mode.
type ControllerElector interface {
	IsController() bool
}

var controllerElector atomic.Pointer[controllerElectorBox]

type peerDigestSourceBox struct {
	fn func() []replication_order.PeerModeDigest
}

var peerDigestSource atomic.Pointer[peerDigestSourceBox]

// SetPeerDigestSource installs the SWIM-gossip peer digest reader used by the
// controller when [replication_order] gossip_aggregation is enabled (#1475).
func SetPeerDigestSource(fn func() []replication_order.PeerModeDigest) {
	if fn == nil {
		peerDigestSource.Store(nil)
		return
	}
	peerDigestSource.Store(&peerDigestSourceBox{fn: fn})
}

func currentPeerDigests() []replication_order.PeerModeDigest {
	box := peerDigestSource.Load()
	if box == nil || box.fn == nil {
		return nil
	}
	return box.fn()
}

type controllerElectorBox struct{ e ControllerElector }

// SetControllerElector installs the process-wide leadership gate. Safe to call
// before the metrics loop starts; nil restores the legacy node-0 behaviour.
func SetControllerElector(e ControllerElector) {
	if e == nil {
		controllerElector.Store(nil)
		return
	}
	controllerElector.Store(&controllerElectorBox{e: e})
}

// IsControllerNode decides whether this node should act as the controller.
func IsControllerNode(serverId int) bool {
	if box := controllerElector.Load(); box != nil && box.e != nil {
		return box.e.IsController()
	}
	return serverId == 0
}

// SystemMetrics defines an interface for getting system metrics.
// This allows for mocking in tests.
type SystemMetrics interface {
	// VirtualMemory returns the virtual memory statistics.
	VirtualMemory() (*mem.VirtualMemoryStat, error)
	// CPUPercent returns the CPU usage percentage.
	CPUPercent() ([]float64, error)
}

// HostPressure reports the busiest CPU percentage and memory utilisation, both
// 0-100. Failed samples report zero, so callers leave their limits unchanged
// rather than reacting to missing data (#1145).
func HostPressure(sm SystemMetrics) (cpu, memUsed float64) {
	if v, err := sm.VirtualMemory(); err == nil {
		memUsed = float64(v.UsedPercent)
	}
	if cpus, err := sm.CPUPercent(); err == nil {
		for _, c := range cpus {
			if c > cpu {
				cpu = c
			}
		}
	}
	return cpu, memUsed
}

// RealSystemMetrics is the implementation of SystemMetrics that uses gopsutil.
type RealSystemMetrics struct{}

// VirtualMemory returns the virtual memory statistics.
func (rsm *RealSystemMetrics) VirtualMemory() (*mem.VirtualMemoryStat, error) {
	return mem.VirtualMemory()
}

// CPUPercent returns the CPU usage percentage.
func (rsm *RealSystemMetrics) CPUPercent() ([]float64, error) {
	return cpu.Percent(0, false)
}

// checkMetricsAndSwap checks the system metrics and determines whether to change the replication mode.
//
// It compares the memory and CPU usage against the configured thresholds and returns the new
// replication index and a boolean indicating whether the mode was changed.
func checkMetricsAndSwap(sm SystemMetrics, currentIndex int, replicationOrder []int, maxThreshPercent, minThreshPercent float64) (int, bool) {
	// ⚡ Bolt: Hoist currentIndex == -1 check to avoid unnecessary work.
	if currentIndex == -1 {
		return currentIndex, false
	}

	v, err := sm.VirtualMemory()
	if err != nil {
		log.Printf("Error getting memory metrics: %v", common.SanitizeLog(err.Error()))
		return currentIndex, false
	}

	// ⚡ Bolt: Use pre-calculated thresholds as percentages to match UsedPercent and CPUPercent (0-100)
	// and avoid dividing by 100 on every tick.
	memUsed := float64(v.UsedPercent)

	// ⚡ Bolt: Short-circuit CPUPercent system call if memory alone exceeds the threshold.
	if memUsed >= maxThreshPercent {
		if currentIndex < len(replicationOrder)-1 {
			log.Printf("Replication changed because cfg.Metrics.MaxThreshold reached")
			return currentIndex + 1, true
		}
		return currentIndex, false
	}

	c, err := sm.CPUPercent()
	if err != nil {
		log.Printf("Error getting cpu metrics: %v", common.SanitizeLog(err.Error()))
		return currentIndex, false
	}
	if len(c) == 0 {
		log.Printf("CPUPercent returned empty slice (errno=%d)", syscall.EIO)
		return currentIndex, false
	}
	cpuUsed := c[0]

	// ⚡ Bolt: Use pre-calculated percent thresholds to avoid division.
	if cpuUsed >= maxThreshPercent {
		if currentIndex < len(replicationOrder)-1 {
			log.Printf("Replication changed because cfg.Metrics.MaxThreshold reached")
			return currentIndex + 1, true
		}
	} else if memUsed < minThreshPercent && cpuUsed < minThreshPercent {
		if currentIndex > 0 {
			log.Printf("Replication changed because resource usage is below MinThreshold")
			return currentIndex - 1, true
		}
	}

	return currentIndex, false
}

// effectiveModeDurability returns the achievable replica copy count for a
// replication mode, bounded by cluster size. ReplicationNone holds only the
// source copy (1); all replicated modes hold up to min(replicationFactor,
// clusterSize) copies (issue #822).
func effectiveModeDurability(mode, replicationFactor, clusterSize int) int {
	if mode == common.ReplicationNone {
		return 1
	}
	if clusterSize < 1 {
		clusterSize = 1
	}
	if replicationFactor < clusterSize {
		return replicationFactor
	}
	return clusterSize
}

// shouldSwitchMode reports whether the metrics controller may move to newIdx
// given the durability floor. Escalating to a higher-durability mode is always
// allowed; degrading to a mode whose achievable replica count falls below the
// configured minimum is refused so durability is never silently lost
// (Rule 9 / issue #822). The floor is disabled when <= 0.
func shouldSwitchMode(minFloor int, replicationOrder []int, newIdx, replicationFactor, clusterSize int) bool {
	if minFloor <= 0 {
		return true
	}
	// Refuse any move to a mode whose achievable replica count falls below the
	// floor. This guards the metastable degrade path (checkMetricsAndSwap and
	// the timeout fallback) against silently dropping durability under load.
	if newIdx >= 0 && newIdx < len(replicationOrder) {
		if effectiveModeDurability(replicationOrder[newIdx], replicationFactor, clusterSize) >= minFloor {
			return true
		}
		log.Printf("WARNING: metrics controller refused to switch to mode %d (durability below configured minimum %d) — holding at current mode", replicationOrder[newIdx], minFloor)
		return false
	}
	return true
}

// ModeStore persists the last replication mode this node observed. It lets a
// restarted or newly-elected controller resume the cluster's mode instead of
// resetting to the first entry of the replication order (Phase 4).
type ModeStore interface {
	LoadMode() (int, bool, error)
	SaveMode(mode int) error
}

// resumeModeIndex returns the index in order matching mode, or 0 when the mode
// is unknown, so a stale persisted value can never wedge the controller.
func resumeModeIndex(order []int, mode int) int {
	for i, m := range order {
		if m == mode {
			return i
		}
	}
	return 0
}

// resumeMode returns the order index matching the persisted mode, falling back
// to 0 when nothing is stored or the value is unreadable/stale.
func resumeMode(order []int, store ModeStore) int {
	if store == nil {
		return 0
	}
	mode, ok, err := store.LoadMode()
	if err != nil {
		log.Printf("AUDIT: could not read persisted replication mode: %v — starting from order[0]", common.SanitizeLog(err.Error()))
		return 0
	}
	if !ok {
		return 0
	}
	idx := resumeModeIndex(order, mode)
	log.Printf("AUDIT: resuming replication mode %d (order index %d) from persisted state", order[idx], idx)
	return idx
}

// persistMode records the selected mode, auditing (not failing) on error: the
// controller must keep working even if the disk is read-only.
func persistMode(order []int, idx int, store ModeStore) {
	if store == nil {
		return
	}
	if err := store.SaveMode(order[idx]); err != nil {
		log.Printf("AUDIT: failed to persist replication mode %d: %v", order[idx], common.SanitizeLog(err.Error()))
	}
}

// GetMetrics is the main loop for the metrics daemon.
//
// It periodically checks the system metrics and, if the polymorphic system is enabled,
// adjusts the replication mode based on the configured thresholds and fallback interval.
// This function is intended to be run as a goroutine and will run indefinitely.
func GetMetrics(ctx context.Context, cfg common.Configuration, serverId int, modeStore ModeStore) {
	if !cfg.Global.PolymorphicSystem {
		log.Printf("Replication will not change because polymorphic_system is set to false")
		return
	}

	log.Printf("Daemon GetMetrics started...")

	if cfg.Metrics.Interval <= 0 {
		log.Printf("ERROR: metrics interval must be positive, got %d — metrics loop not started", cfg.Metrics.Interval)
		return
	}

	replicationOrder := cfg.Global.ReplicationOrder
	if len(replicationOrder) == 0 {
		log.Printf("ERROR: replication_order is empty — metrics loop not started")
		return
	}

	tracker := newReplicationOrderTracker(cfg)
	orderStore := openReplicationOrderStore(cfg, serverId, tracker)
	if orderStore != nil {
		defer func() { _ = orderStore.Close() }()
	}
	adaptive := initAdaptiveThresholds(cfg, serverId)
	if adaptive != nil {
		defer func() {
			setAdaptiveSnapshot(nil)
			_ = adaptive.Close()
		}()
	}

	c := &metricsController{
		cfg:      cfg,
		adaptive: adaptive,
		// ⚡ Bolt: hoist constant AuthToken padding out of the loop.
		authToken:        []byte(common.PadString(cfg.Global.AuthToken, common.AuthTokenLength)),
		order:            replicationOrder,
		store:            modeStore,
		sm:               &RealSystemMetrics{},
		minFloor:         cfg.Global.MinimumDurabilityFactor,
		clusterSize:      len(cfg.Daemons),
		maxThreshPercent: cfg.Metrics.MaxThreshold * 100,
		minThreshPercent: cfg.Metrics.MinThreshold * 100,
		fallback:         time.Duration(cfg.Metrics.FallbackInterval) * time.Millisecond,
		// Phase 4: resume the mode this node last observed (it receives every
		// push), so a controller restart or takeover does not downgrade.
		currentIndex:   resumeMode(replicationOrder, modeStore),
		start:          time.Now(),
		tracker:        tracker,
		peerSeen:       make(map[int32]int64),
		peerDigestLast: make(map[int32]map[int]replication_order.ModeDigest),
		persistStore:   orderStore,
		persistEvery:   time.Duration(cfg.ReplicationOrder.PersistIntervalSeconds) * time.Second,
		decayEvery:     time.Duration(cfg.ReplicationOrder.ScoreDecaySeconds) * time.Second,
		decayFactor:    cfg.ReplicationOrder.ScoreDecayFactor,
		lastDecay:      time.Now(),
		lastPersist:    time.Now(),
		canaryEvery:    time.Duration(cfg.ReplicationOrder.CanaryIntervalSeconds) * time.Second,
		canaryMode:     cfg.ReplicationOrder.CanaryMode,
		lastCanary:     time.Now(),
	}
	leader := IsControllerNode(serverId)
	if c.currentIndex >= 0 && c.currentIndex < len(c.order) {
		replication_order.SetActiveMode(c.order[c.currentIndex])
	}
	announceReplicationMode(cfg, c, modeStore, serverId)

	ticker := time.NewTicker(time.Duration(cfg.Metrics.Interval) * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			nowLeader := IsControllerNode(serverId)
			if nowLeader && !leader {
				// Takeover (#1144): announce the mode this node resumed from its
				// persisted state so the cluster converges immediately instead of
				// waiting for the next threshold crossing.
				log.Printf("Coordination: node %d acquired the metrics-controller role", serverId)
				persistMode(c.order, c.currentIndex, modeStore)
				pushNewReplicationMode(cfg, c.authToken, c.order[c.currentIndex])
			}
			leader = nowLeader
			if !leader {
				continue
			}
			c.step()
		}
	}
}

// newReplicationOrderTracker builds the self-tuning replication-mode tracker
// from config (#1146). Returns nil when replication_order is disabled, in which
// case the static config order is used verbatim (zero behavioral change).
func newReplicationOrderTracker(cfg common.Configuration) *replication_order.Reorderer {
	if !cfg.ReplicationOrder.Enabled {
		// Clear any previous snapshot so a reloaded config cannot leave stale
		// score gauges on the scrape.
		replication_order.SetExportSnapshot(nil)
		log.Printf("ADAPTIVE-ORDER: disabled; using static config replication order")
		return nil
	}
	weights := replication_order.Weights{
		Success:    cfg.ReplicationOrder.SuccessWeight,
		Latency:    cfg.ReplicationOrder.LatencyWeight,
		Throughput: cfg.ReplicationOrder.ThroughputWeight,
		Error:      cfg.ReplicationOrder.ErrorWeight,
	}
	tracker := replication_order.NewReorderer(
		replication_order.NewTracker(cfg.Global.ReplicationOrder, cfg.ReplicationOrder.Alpha,
			cfg.ReplicationOrder.MinSamples, weights,
			replication_order.WithUnmeasuredLatencyPrior(cfg.ReplicationOrder.UnmeasuredLatencyPrior),
			replication_order.WithSizeBuckets(cfg.ReplicationOrder.SizeBuckets)),
		time.Duration(cfg.ReplicationOrder.ReevaluateSeconds)*time.Second,
		replication_order.WithReorderMinScoreDelta(cfg.ReplicationOrder.MinScoreDelta),
		replication_order.WithReorderMaxChanges(cfg.ReplicationOrder.MaxOrderChanges,
			time.Duration(cfg.ReplicationOrder.OrderChangeWindowSeconds)*time.Second),
	)
	// Publish for the Prometheus scrape (#1146): per-mode score and samples.
	replication_order.SetExportSnapshot(tracker)
	mode := cfg.ReplicationOrder.Mode
	if mode == "" {
		mode = common.ReplicationOrderModeAuto
	}
	log.Printf("ADAPTIVE-ORDER: self-tuning replication-mode order active (mode=%s reevaluate=%ds)", mode, cfg.ReplicationOrder.ReevaluateSeconds)
	return tracker
}

// announceReplicationMode publishes the current replication mode to the cluster
// when this node is the controller lease holder, or stands by otherwise (#1144).
func announceReplicationMode(cfg common.Configuration, c *metricsController, modeStore ModeStore, serverId int) {
	if IsControllerNode(serverId) {
		persistMode(c.order, c.currentIndex, modeStore)
		_, _ = pushNewReplicationMode(cfg, c.authToken, c.order[c.currentIndex])
	} else {
		log.Printf("Coordination: node %d is not the metrics-controller lease holder; standing by", serverId)
	}
}

// metricsController holds the polymorphic loop state so the loop body stays
// readable and within the complexity budget.
type metricsController struct {
	cfg              common.Configuration
	authToken        []byte
	order            []int
	store            ModeStore
	sm               SystemMetrics
	minFloor         int
	clusterSize      int
	maxThreshPercent float64
	minThreshPercent float64
	fallback         time.Duration
	currentIndex     int
	start            time.Time
	adaptive         *AdaptiveThresholds
	tracker          *replication_order.Reorderer // nil: static config order (zero behavioral change)
	shadowOrder      []int                        // warn-mode last proposed order
	peerSeen         map[int32]int64
	peerDigestLast   map[int32]map[int]replication_order.ModeDigest
	canaryEvery      time.Duration
	canaryMode       int
	lastCanary       time.Time
	persistStore     *replication_order.Store
	persistEvery     time.Duration
	lastPersist      time.Time
	decayEvery       time.Duration
	decayFactor      float64
	lastDecay        time.Time
}

// aggregatePeerDigests merges each peer's newest SWIM-gossip mode digest into
// the tracker and ignores unchanged snapshots (#1475).
func (c *metricsController) aggregatePeerDigests() {
	if c.tracker == nil || !c.cfg.ReplicationOrder.GossipAggregation {
		return
	}
	if c.peerSeen == nil {
		c.peerSeen = make(map[int32]int64)
	}
	if c.peerDigestLast == nil {
		c.peerDigestLast = make(map[int32]map[int]replication_order.ModeDigest)
	}
	for _, peer := range currentPeerDigests() {
		if peer.UpdatedUnixNano <= c.peerSeen[peer.PeerID] {
			continue
		}
		deltas, next := peerDigestDeltas(c.peerDigestLast[peer.PeerID], peer.Entries)
		c.tracker.MergeModeDigests(deltas)
		c.peerSeen[peer.PeerID] = peer.UpdatedUnixNano
		c.peerDigestLast[peer.PeerID] = next
	}
}

func peerDigestDeltas(prev map[int]replication_order.ModeDigest, entries []replication_order.ModeDigest) ([]replication_order.ModeDigest, map[int]replication_order.ModeDigest) {
	next := make(map[int]replication_order.ModeDigest, len(entries))
	deltas := make([]replication_order.ModeDigest, 0, len(entries))
	for _, d := range entries {
		delta := d
		if old, ok := prev[d.Mode]; ok {
			if d.Samples >= old.Samples {
				delta.Samples = d.Samples - old.Samples
			} else {
				// Counter reset: treat the new cumulative snapshot as the delta.
				delta.Samples = d.Samples
			}
		}
		if delta.Samples > 0 {
			deltas = append(deltas, delta)
		}
		next[d.Mode] = d
	}
	return deltas, next
}

func (c *metricsController) applyDecay(now time.Time) {
	if c.tracker == nil || c.decayEvery <= 0 || c.decayFactor <= 0 {
		return
	}
	if now.Sub(c.lastDecay) < c.decayEvery {
		return
	}
	c.tracker.DecayIdleAt(c.decayFactor, c.decayEvery, now)
	c.lastDecay = now
}

// applyCanary periodically probes the configured canary mode when enabled
// (#1480). It is disabled by default (CanaryMode < 0 or interval 0).
func (c *metricsController) applyCanary(now time.Time) {
	if c.tracker == nil || c.canaryEvery <= 0 || c.canaryMode < 0 || len(c.order) == 0 {
		return
	}
	if now.Sub(c.lastCanary) < c.canaryEvery {
		return
	}
	c.lastCanary = now
	idx := indexOfMode(c.order, c.canaryMode)
	if idx < 0 || idx == c.currentIndex {
		return
	}
	if !shouldSwitchMode(c.minFloor, c.order, idx, c.cfg.Global.ReplicationFactor, c.clusterSize) {
		return
	}
	log.Printf("ADAPTIVE-ORDER [canary]: probing mode %d", c.canaryMode)
	c.switchTo(idx)
}

func indexOfMode(order []int, mode int) int {
	for i, m := range order {
		if m == mode {
			return i
		}
	}
	return -1
}

func (c *metricsController) maybePersist(now time.Time) {
	if c.tracker == nil || c.persistStore == nil || c.persistEvery <= 0 {
		return
	}
	if now.Sub(c.lastPersist) < c.persistEvery {
		return
	}
	if err := c.persistStore.Save(c.tracker.Snapshot()); err != nil {
		log.Printf("ADAPTIVE-ORDER: persist failed: %v", common.SanitizeLog(err.Error()))
	}
	c.lastPersist = now
}

// refreshOrder updates the controller order from the tracker. In warn mode the
// proposal is logged but the live switch order is left unchanged (#1474).
func (c *metricsController) refreshOrder() {
	if c.tracker == nil {
		return
	}
	proposed := c.tracker.Order()
	if c.cfg.ReplicationOrder.IsWarn() {
		if !sameOrder(c.shadowOrder, proposed) {
			log.Printf("ADAPTIVE-ORDER [warn]: proposed order %v (live order unchanged %v)", proposed, c.order)
			c.shadowOrder = proposed
		}
		return
	}
	active := -1
	if c.currentIndex >= 0 && c.currentIndex < len(c.order) {
		active = c.order[c.currentIndex]
	}
	c.order = proposed
	if len(c.order) == 0 {
		c.currentIndex = 0
		return
	}
	if active >= 0 && c.order[0] != active && c.cfg.ReplicationOrder.PromotionPolicy != "follow_active" {
		if shouldSwitchMode(c.minFloor, c.order, 0, c.cfg.Global.ReplicationFactor, c.clusterSize) {
			c.switchTo(0)
			return
		}
	}
	if active >= 0 {
		if idx := indexOfMode(c.order, active); idx >= 0 {
			c.currentIndex = idx
			return
		}
	}
	if c.currentIndex >= len(c.order) {
		c.currentIndex = len(c.order) - 1
	}
}

func sameOrder(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// step evaluates one tick: a metric-driven switch first, then the timeout
// fallback, both respecting the durability floor.
func (c *metricsController) step() {
	// #1475: decay stale confidence, merge gossip digests, then refresh.
	now := time.Now()
	c.applyDecay(now)
	c.aggregatePeerDigests()
	// #1146: refresh the order from the tracker each tick so the controller
	// converges to better-performing modes. A nil tracker leaves c.order as
	// the static config order; warn mode only logs proposals (#1474).
	c.refreshOrder()
	c.applyCanary(now)
	c.maybePersist(now)
	maxPct, minPct := c.thresholds()
	if idx, changed := checkMetricsAndSwap(c.sm, c.currentIndex, c.order, maxPct, minPct); changed {
		if shouldSwitchMode(c.minFloor, c.order, idx, c.cfg.Global.ReplicationFactor, c.clusterSize) {
			c.switchTo(idx)
		}
	}
	if time.Since(c.start) > c.fallback {
		c.applyFallback()
	}
}

// thresholds returns the pair in force, feeding the learner when adaptive
// thresholds are enabled.
func (c *metricsController) thresholds() (maxPct, minPct float64) {
	if c.adaptive == nil {
		return c.maxThreshPercent, c.minThreshPercent
	}
	// The loop acts on memory pressure, so that is the signal it learns from.
	if v, err := c.sm.VirtualMemory(); err == nil {
		t := c.adaptive.Observe(float64(v.UsedPercent))
		c.adaptive.MaybePersist(time.Now())
		return t.Max, t.Min
	}
	t := c.adaptive.Thresholds()
	return t.Max, t.Min
}

// switchTo adopts an order index, persists it and broadcasts it.
func (c *metricsController) switchTo(idx int) {
	c.currentIndex = idx
	mode := c.order[idx]
	replication_order.RecordModeSwitch()
	replication_order.SetActiveMode(mode)
	persistMode(c.order, idx, c.store)
	// The broadcast is synchronous (it waits for peer ACKs, bounded by the
	// propagation timeout), so its duration is the mode's real propagation
	// latency — the signal the scorer ranks on (#1146).
	started := time.Now()
	_, failed := pushNewReplicationMode(c.cfg, c.authToken, mode)
	if failed > 0 {
		log.Printf("ADAPTIVE-ORDER: mode %d broadcast had %d failed peer(s)", mode, failed)
	}
	// A failed peer propagation is recorded as a failure so success/error
	// signals reflect partial as well as total broadcast failure.
	c.observeMode(mode, failed == 0, time.Since(started))
	c.start = time.Now()
}

// observeMode records the outcome of using mode so the tracker can re-rank
// modes by observed performance (#1146): success/failure plus the measured
// broadcast latency. Throughput is not measured (the payload is metadata-sized,
// so its bytes say nothing about a mode's data-path cost).
func (c *metricsController) observeMode(mode int, success bool, latency time.Duration) {
	if c.tracker == nil {
		return
	}
	result := replication_order.ModeResult{Success: success}
	if latency > 0 {
		result.LatencyNs = latency.Nanoseconds()
	}
	c.tracker.Observe(mode, result)
}

// applyFallback steps one mode down after the interval, unless the durability
// floor forbids it.
func (c *metricsController) applyFallback() {
	if c.currentIndex == 0 {
		log.Printf("Replication method has no fallback")
		return
	}
	if !shouldSwitchMode(c.minFloor, c.order, c.currentIndex-1, c.cfg.Global.ReplicationFactor, c.clusterSize) {
		log.Printf("Replication fallback held because of durability floor")
		c.start = time.Now()
		return
	}
	log.Printf("Replication fallback because of timeout")
	c.switchTo(c.currentIndex - 1)
}

func openReplicationOrderStore(cfg common.Configuration, serverId int, tracker *replication_order.Reorderer) *replication_order.Store {
	if tracker == nil || cfg.ReplicationOrder.PersistIntervalSeconds <= 0 {
		return nil
	}
	storePath := filepath.Join(dataDirFor(cfg.Daemons, serverId), "replication_order.db")
	st, err := replication_order.OpenStore(storePath)
	if err != nil {
		log.Printf("ADAPTIVE-ORDER: persistence disabled: %v", common.SanitizeLog(err.Error()))
		return nil
	}
	stats, err := st.Load()
	if err != nil {
		log.Printf("ADAPTIVE-ORDER: failed to restore stats: %v", common.SanitizeLog(err.Error()))
		return st
	}
	if len(stats) > 0 {
		tracker.Restore(stats)
		log.Printf("ADAPTIVE-ORDER: restored %d persisted mode stat(s)", len(stats))
	}
	return st
}

func initAdaptiveThresholds(cfg common.Configuration, serverId int) *AdaptiveThresholds {
	if !cfg.Adaptive.Enabled {
		return nil
	}
	a, err := NewAdaptiveThresholds(cfg.Adaptive.Alpha, cfg.Adaptive.MinSamples,
		cfg.Metrics.MaxThreshold*100, cfg.Metrics.MinThreshold*100,
		time.Duration(cfg.Adaptive.PersistInterval)*time.Second,
		dataDirFor(cfg.Daemons, serverId))
	if err != nil {
		log.Printf("ADAPTIVE: thresholds disabled: %v", common.SanitizeLog(err.Error()))
		return nil
	}
	setAdaptiveSnapshot(a)
	log.Printf("ADAPTIVE: self-tuning thresholds enabled (alpha=%.2f, min_samples=%d)", cfg.Adaptive.Alpha, cfg.Adaptive.MinSamples)
	return a
}
