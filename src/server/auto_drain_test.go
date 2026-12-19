package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/p2p"
	"github.com/alsotoes/momo/src/storage"
)

func autoDrainCfg() common.ConfigurationAutoDrain {
	return common.ConfigurationAutoDrain{
		Enabled: true, IntervalSeconds: 1, DiskPercent: 95, MemoryPercent: 90,
		GoroutineCount: 10000, ReadLatencyMs: 0, SustainSamples: 3,
		CooldownSeconds: 60, TimeoutSeconds: 5,
	}
}

func TestAutoDrainHysteresisAndCompletion(t *testing.T) {
	cfg := autoDrainCfg()
	health := autoDrainHealth{DiskPercent: 99}
	completed := false
	marked := []bool{}
	ctrl := newAutoDrainController(cfg, func() (autoDrainHealth, bool) { return health, true },
		func(d bool) { marked = append(marked, d) },
		func(ctx context.Context) error { return nil },
		func() { completed = true }, NewMetricsCollector())
	first := ctrl.Evaluate()
	second := ctrl.Evaluate()
	if first || second {
		t.Fatal("must not drain before sustain_samples")
	}
	if st := ctrl.Status(); st.ConsecutiveUnhealthy != 2 || st.Draining {
		t.Fatalf("status after 2 samples: %+v", st)
	}
	if !ctrl.Evaluate() {
		t.Fatal("third consecutive unhealthy sample should drain")
	}
	if !completed || len(marked) != 1 || !marked[0] {
		t.Fatalf("completion/marking wrong: completed=%v marked=%v", completed, marked)
	}
	st := ctrl.Status()
	if st.Triggered != 1 || st.Completed != 1 || st.Aborted != 0 {
		t.Fatalf("status: %+v", st)
	}
	if ctrl.Evaluate() {
		t.Fatal("draining controller must not evaluate again")
	}
}

func TestAutoDrainHealthyResetsStreakAndInvalidTelemetryAborts(t *testing.T) {
	ctrl := newAutoDrainController(autoDrainCfg(), func() (autoDrainHealth, bool) {
		return autoDrainHealth{DiskPercent: 99}, true
	}, nil, nil, nil, NewMetricsCollector())
	ctrl.Evaluate()
	ctrl.Evaluate()
	ctrl.sample = func() (autoDrainHealth, bool) { return autoDrainHealth{DiskPercent: 10}, true }
	ctrl.Evaluate()
	if st := ctrl.Status(); st.ConsecutiveUnhealthy != 0 {
		t.Fatalf("healthy sample must reset streak: %+v", st)
	}
	// Contradictory telemetry (NaN) and sampler error reset and never trigger.
	ctrl.sample = func() (autoDrainHealth, bool) { return autoDrainHealth{DiskPercent: 99, MemoryPercent: -1}, true }
	for i := 0; i < 5; i++ {
		if ctrl.Evaluate() {
			t.Fatal("invalid telemetry must not trigger")
		}
	}
	ctrl.sample = func() (autoDrainHealth, bool) { return autoDrainHealth{}, false }
	if ctrl.Evaluate() {
		t.Fatal("invalid sample must not trigger")
	}
}

func TestAutoDrainFailureAbortsSafelyAndHonorsCooldown(t *testing.T) {
	now := time.Unix(1000, 0)
	cfg := autoDrainCfg()
	cfg.SustainSamples = 1
	marked := []bool{}
	attempts := 0
	ctrl := newAutoDrainController(cfg, func() (autoDrainHealth, bool) {
		return autoDrainHealth{MemoryPercent: 99}, true
	}, func(d bool) { marked = append(marked, d) }, func(ctx context.Context) error {
		attempts++
		return errors.New("peer timeout")
	}, nil, NewMetricsCollector())
	ctrl.now = func() time.Time { return now }
	if ctrl.Evaluate() {
		t.Fatal("failed migration must not complete")
	}
	if ctrl.Draining() {
		t.Fatal("failed migration must leave node not draining")
	}
	if len(marked) != 2 || !marked[0] || marked[1] {
		t.Fatalf("drained mark must be toggled true then false: %v", marked)
	}
	if st := ctrl.Status(); st.Aborted != 1 || st.Completed != 0 || st.Triggered != 1 {
		t.Fatalf("status: %+v", st)
	}
	// Cooldown suppresses immediate retry.
	if ctrl.Evaluate() || attempts != 1 {
		t.Fatalf("cooldown must suppress retry; attempts=%d", attempts)
	}
	now = now.Add(61 * time.Second)
	_ = ctrl.Evaluate()
	if attempts != 2 {
		t.Fatalf("attempt after cooldown = %d, want 2", attempts)
	}
}

func TestAutoDrainNilAndDisabled(t *testing.T) {
	var nilCtrl *autoDrainController
	if nilCtrl.Draining() || nilCtrl.Evaluate() || nilCtrl.Status().Enabled {
		t.Fatal("nil controller must be inert")
	}
	cfg := autoDrainCfg()
	cfg.Enabled = false
	ctrl := newAutoDrainController(cfg, func() (autoDrainHealth, bool) { return autoDrainHealth{DiskPercent: 99}, true }, nil, nil, nil, nil)
	if ctrl.Evaluate() {
		t.Fatal("disabled controller must not trigger")
	}
}

func TestAutoDrainMetricsHealthAndPlacementExclusion(t *testing.T) {
	mc := NewMetricsCollector()
	st := AutoDrainStatus{Enabled: true, Draining: true, Triggered: 2, Completed: 1, Aborted: 1,
		ConsecutiveUnhealthy: 3, LastReason: "disk 99.0% >= 95.0%", DiskPercent: 99, MemoryPercent: 50, Goroutines: 20}
	mc.SetAutoDrainStatus(func() AutoDrainStatus { return st })
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_auto_drain_triggers_total 2",
		"momo_auto_drain_completed_total 1",
		"momo_auto_drain_aborted_total 1",
		"momo_auto_drain_draining 1",
		"momo_auto_drain_consecutive_unhealthy 3",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	rec := httptest.NewRecorder()
	mc.detailedHealthHandler(rec, httptest.NewRequest(http.MethodGet, "/health/detailed", nil))
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	block, ok := body["auto_drain"].(map[string]any)
	if !ok || block["draining"] != true || block["triggered"] != float64(2) {
		t.Fatalf("auto_drain block = %v", body["auto_drain"])
	}

	// Drained nodes are excluded from new placement.
	cm := common.NewClusterMap([]*common.Daemon{{Host: "a"}, {Host: "b"}, {Host: "c"}})
	cm.Nodes[0].Drained.Store(true)
	for i := 0; i < 32; i++ {
		pl, err := cm.Placement("hash-"+string(rune('a'+i)), 2)
		if err != nil {
			t.Fatalf("placement: %v", err)
		}
		for _, n := range pl {
			if n.ID == 0 {
				t.Fatal("drained node must not be placed")
			}
		}
	}
}

func TestAutoDrainRunLoopAndSampler(t *testing.T) {
	cfg := autoDrainCfg()
	cfg.IntervalSeconds = 1
	cfg.SustainSamples = 1
	done := make(chan struct{})
	ctrl := newAutoDrainController(cfg, func() (autoDrainHealth, bool) {
		return autoDrainHealth{ReadLatencyMs: 999}, true
	}, nil, func(ctx context.Context) error { return nil }, func() { close(done) }, NewMetricsCollector())
	ctrl.cfg.ReadLatencyMs = 100
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go ctrl.Run(ctx)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not trigger within interval")
	}

	// Threshold reason coverage for memory, goroutine and latency signals.
	if r := ctrl.thresholdReason(autoDrainHealth{MemoryPercent: 99}); r == "" {
		t.Fatal("memory reason missing")
	}
	if r := ctrl.thresholdReason(autoDrainHealth{Goroutines: 10001}); r == "" {
		t.Fatal("goroutine reason missing")
	}
	if r := ctrl.thresholdReason(autoDrainHealth{ReadLatencyMs: 200}); r == "" {
		t.Fatal("latency reason missing")
	}

	// Sampler returns valid bounded values with a real CAS store.
	s, err := storage.NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	mc := NewMetricsCollector()
	mc.RecordOperationLatency("download", 20*time.Millisecond)
	sample := newAutoDrainSampler(s, mc)
	h, ok := sample()
	if !ok || h.ReadLatencyMs <= 0 || h.Goroutines <= 0 {
		t.Fatalf("sampler = %+v ok=%v", h, ok)
	}
	// Non-CAS store path still works.
	if h, ok := newAutoDrainSampler(nil, nil)(); !ok || h.Goroutines <= 0 {
		t.Fatalf("nil-store sampler = %+v ok=%v", h, ok)
	}
}

func TestAutoDrainObservePeerDrain(t *testing.T) {
	cm := common.NewClusterMap([]*common.Daemon{{Host: "a"}, {Host: "b"}})
	rt := &daemonRuntime{cmap: cm}
	rt.observePeerDrain(1, true)
	if !cm.Nodes[1].Drained.Load() {
		t.Fatal("peer drain not applied")
	}
	rt.observePeerDrain(1, false)
	if cm.Nodes[1].Drained.Load() {
		t.Fatal("peer undrain not applied")
	}
	rt.observePeerDrain(99, true) // out of range must be ignored
	rt2 := &daemonRuntime{}
	rt2.observePeerDrain(0, true)
}

func TestAutoDrainRuntimeMigrateNoRebuildSource(t *testing.T) {
	rt := &daemonRuntime{cfg: common.Configuration{AutoDrain: autoDrainCfg()}}
	if err := rt.autoDrainMigrate(context.Background()); err != nil {
		t.Fatalf("no rebuild source should be a safe no-op: %v", err)
	}
	rt2 := &daemonRuntime{cfg: common.Configuration{AutoDrain: autoDrainCfg()}, store: &storage.CASStore{}}
	if err := rt2.autoDrainMigrate(context.Background()); err != nil {
		t.Fatalf("untyped/no rebuild source should no-op: %v", err)
	}
}

func TestAutoDrainRuntimeStartAndMigrationPeers(t *testing.T) {
	cfg := common.Configuration{AutoDrain: autoDrainCfg()}
	cfg.AutoDrain.IntervalSeconds = 3600
	cfg.AutoDrain.DiskPercent = 100
	cfg.AutoDrain.MemoryPercent = 100
	cfg.AutoDrain.GoroutineCount = 1000000
	rt := &daemonRuntime{cfg: cfg, metrics: NewMetricsCollector()}
	ctx, cancel := context.WithCancel(context.Background())
	rt.startAutoDrain(ctx)
	cancel()
	if rt.autoDrain == nil {
		t.Fatal("startAutoDrain should install controller when enabled")
	}

	// Real CAS store + rebuild source with no local blobs: migrate returns nil.
	s, err := storage.NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	cm := common.NewClusterMap([]*common.Daemon{{Host: "a"}, {Host: "b"}})
	rt2 := &daemonRuntime{
		cfg:   common.Configuration{AutoDrain: autoDrainCfg(), Rebalance: common.ConfigurationRebalance{MaxShedPerCycle: 1}},
		store: s, rebuildSrc: &DaemonRebuildSource{cmap: cm, serverID: 0, replicationFactor: 2},
	}
	if err := rt2.autoDrainMigrate(context.Background()); err != nil {
		t.Fatalf("empty migration: %v", err)
	}
}

func TestRebalanceRunPassHonorsPausedQoS(t *testing.T) {
	s, err := storage.NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	if err := s.EnableRecoveryQoS(common.ConfigurationRecoveryQoS{Enabled: true, PauseLatencyMs: 10, ResumeLatencyMs: 5}); err != nil {
		t.Fatalf("qos: %v", err)
	}
	s.RecoveryQoS().ObserveForeground(100, 0)
	r := &rebalanceRunner{store: s, pusher: &DaemonRebuildSource{}, cmap: common.NewClusterMap([]*common.Daemon{{Host: "a"}})}
	ran := false
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	r.runPass(ctx, "placement", func() (int, error) { ran = true; return 0, nil })
	if ran {
		t.Fatal("paused QoS must skip rebalance pass")
	}
	// Unpaused QoS runs the pass.
	s.RecoveryQoS().ObserveForeground(0, 0)
	r.runPass(context.Background(), "placement", func() (int, error) { ran = true; return 1, nil })
	if !ran {
		t.Fatal("unpaused QoS should run rebalance pass")
	}
}

func TestPlacementMismatchGuardAndObserver(t *testing.T) {
	mc := NewMetricsCollector()
	cm := common.NewClusterMap([]*common.Daemon{{Host: "a"}, {Host: "b"}})
	rt := &daemonRuntime{cmap: cm, metrics: mc, placementFingerprint: common.PlacementFingerprint(cm)}
	rt.observePeerPlacement(1, p2p.PlacementInfo{Fingerprint: rt.placementFingerprint, Epoch: 0})
	if rt.placementMismatch.Load() {
		t.Fatal("matching fingerprint must not mismatch")
	}
	rt.observePeerPlacement(1, p2p.PlacementInfo{Fingerprint: "different", Epoch: 0})
	if !rt.placementMismatch.Load() {
		t.Fatal("different fingerprint must set mismatch")
	}
	if ok, can := rt.announceMetadataStatus(nil, "peer", common.FileMetadata{}, ""); ok || can {
		t.Fatal("mismatch must refuse new writes")
	}
	rt3 := &daemonRuntime{metrics: mc, cmap: cm, placementFingerprint: rt.placementFingerprint, placementEpoch: 1}
	rt3.observePeerPlacement(1, p2p.PlacementInfo{Fingerprint: rt.placementFingerprint, Epoch: 2})
	if !rt3.placementMismatch.Load() {
		t.Fatal("higher peer epoch must set mismatch")
	}
	// Empty local or peer fingerprint is ignored safely.
	rt2 := &daemonRuntime{metrics: mc}
	rt2.observePeerPlacement(1, p2p.PlacementInfo{Fingerprint: "x"})
	rt.observePeerPlacement(1, p2p.PlacementInfo{})
}
