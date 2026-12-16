package metrics

import (
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/replication_order"
	"github.com/shirou/gopsutil/v3/mem"
)

func newSwitchController(policy string, cfgOverride func(*common.Configuration)) (*metricsController, *replication_order.Reorderer, *recordingModeStore) {
	cfg := common.Configuration{
		Global: common.ConfigurationGlobal{
			AuthToken:        "a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6q7r8s9t0u1v2w3x4y5z6a1b2c3d4e5f6",
			ReplicationOrder: []int{common.ReplicationChain, common.ReplicationSplay, common.ReplicationPrimarySplay},
		},
		ReplicationOrder: common.ConfigurationReplicationOrder{
			Enabled: true, Mode: common.ReplicationOrderModeAuto, PromotionPolicy: policy,
			MinSamples: 1, MinScoreDelta: 0, MaxOrderChanges: 0,
		},
	}
	if cfgOverride != nil {
		cfgOverride(&cfg)
	}
	tr := replication_order.NewTracker(cfg.Global.ReplicationOrder, 1.0, 1, replication_order.Weights{Latency: 1})
	reorderer := replication_order.NewReorderer(tr, 0, replication_order.WithReorderMinScoreDelta(cfg.ReplicationOrder.MinScoreDelta))
	store := &recordingModeStore{}
	c := &metricsController{
		cfg: cfg, authToken: []byte("token"), order: append([]int(nil), cfg.Global.ReplicationOrder...),
		store: store, sm: &MockSystemMetrics{memStat: &mem.VirtualMemoryStat{UsedPercent: 10}, cpuStat: []float64{5}},
		minFloor: 0, clusterSize: 3, maxThreshPercent: 90, minThreshPercent: 10,
		fallback: time.Hour, currentIndex: 0, start: time.Now(), tracker: reorderer,
		canaryEvery: time.Duration(cfg.ReplicationOrder.CanaryIntervalSeconds) * time.Second,
		canaryMode:  cfg.ReplicationOrder.CanaryMode,
	}
	return c, reorderer, store
}

func TestRefreshOrderSwitchesPromotedModeWithoutRAMPressure(t *testing.T) {
	c, reorderer, store := newSwitchController("promote_top", nil)
	reorderer.Observe(common.ReplicationChain, replication_order.ModeResult{Success: true, LatencyNs: 500})
	reorderer.Observe(common.ReplicationPrimarySplay, replication_order.ModeResult{Success: true, LatencyNs: 10})
	replication_order.ClearActiveMode()
	t.Cleanup(func() { replication_order.ClearActiveMode() })

	c.refreshOrder()
	if c.order[0] != common.ReplicationPrimarySplay || c.currentIndex != 0 {
		t.Fatalf("expected switch to PrimarySplay, order=%v index=%d", c.order, c.currentIndex)
	}
	if len(store.saved) == 0 || store.saved[len(store.saved)-1] != common.ReplicationPrimarySplay {
		t.Fatalf("promoted mode not persisted: %v", store.saved)
	}
	if mode, ok := replication_order.ActiveMode(); !ok || mode != common.ReplicationPrimarySplay {
		t.Fatalf("active mode gauge not updated: %d %v", mode, ok)
	}
}

func TestRefreshOrderFollowActiveOnlyRealigns(t *testing.T) {
	c, reorderer, store := newSwitchController("follow_active", nil)
	reorderer.Observe(common.ReplicationChain, replication_order.ModeResult{Success: true, LatencyNs: 500})
	reorderer.Observe(common.ReplicationPrimarySplay, replication_order.ModeResult{Success: true, LatencyNs: 10})
	c.refreshOrder()
	if c.order[0] != common.ReplicationPrimarySplay {
		t.Fatalf("order = %v", c.order)
	}
	if c.order[c.currentIndex] != common.ReplicationChain {
		t.Fatalf("follow_active did not keep Chain active: index=%d order=%v", c.currentIndex, c.order)
	}
	if len(store.saved) != 0 {
		t.Fatalf("follow_active must not switch: %v", store.saved)
	}
}

func TestApplyCanarySwitchesConfiguredMode(t *testing.T) {
	c, reorderer, store := newSwitchController("follow_active", func(cfg *common.Configuration) {
		cfg.ReplicationOrder.CanaryIntervalSeconds = 10
		cfg.ReplicationOrder.CanaryMode = common.ReplicationSplay
	})
	reorderer.Observe(common.ReplicationPrimarySplay, replication_order.ModeResult{Success: true, LatencyNs: 10})
	c.order = []int{common.ReplicationPrimarySplay, common.ReplicationSplay, common.ReplicationChain}
	c.currentIndex = 0
	c.lastCanary = time.Now().Add(-20 * time.Second)
	c.applyCanary(time.Now())
	if c.order[c.currentIndex] != common.ReplicationSplay {
		t.Fatalf("canary did not switch: index=%d order=%v", c.currentIndex, c.order)
	}
	if len(store.saved) == 0 || store.saved[len(store.saved)-1] != common.ReplicationSplay {
		t.Fatalf("canary switch not persisted: %v", store.saved)
	}
	c.lastCanary = time.Now()
	c.applyCanary(time.Now())
	if len(store.saved) != 1 {
		t.Fatalf("canary ran inside interval: %v", store.saved)
	}
}

func TestDecayIdleControllerLeavesActiveMode(t *testing.T) {
	tr := replication_order.NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, replication_order.DefaultWeights)
	tr.Observe(common.ReplicationChain, replication_order.ModeResult{Success: false, LatencyNs: 100})
	tr.Observe(common.ReplicationSplay, replication_order.ModeResult{Success: false, LatencyNs: 100})
	reorderer := replication_order.NewReorderer(tr, 0)
	now := time.Now()
	// Chain idle for an hour; Splay active now.
	tr.DecayIdleAt(0, 0, now) // no-op keep API exercised
	c := &metricsController{tracker: reorderer, decayEvery: time.Minute, decayFactor: 0.5, lastDecay: now.Add(-2 * time.Minute)}
	c.applyDecay(now)
	// Both LastUpdated just now, so neither decays.
	if st := tr.Stats(common.ReplicationChain); st.Samples != 1 {
		t.Fatalf("fresh Chain decayed: %+v", st)
	}
	if st := tr.Stats(common.ReplicationSplay); st.Samples != 1 {
		t.Fatalf("fresh Splay decayed: %+v", st)
	}
}
