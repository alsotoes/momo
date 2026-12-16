package server

import (
	"sync"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/metrics"
	"github.com/alsotoes/momo/src/replication_order"
)

type recordingDataPathObserver struct {
	mu      sync.Mutex
	modes   []int
	results []replication_order.ModeResult
}

func (o *recordingDataPathObserver) Observe(mode int, result replication_order.ModeResult) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.modes = append(o.modes, mode)
	o.results = append(o.results, result)
}

func (o *recordingDataPathObserver) count() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.results)
}

func dataPathConfig(source string, enabled bool) common.Configuration {
	return common.Configuration{
		Global: common.ConfigurationGlobal{
			ReplicationOrder: []int{common.ReplicationChain, common.ReplicationSplay, common.ReplicationPrimarySplay, common.ReplicationNone},
		},
		ReplicationOrder: common.ConfigurationReplicationOrder{
			Enabled:                enabled,
			ObservationSource:      source,
			UnmeasuredLatencyPrior: 0.5,
		},
	}
}

func TestFinalizeObservesControllerLocalDataPath(t *testing.T) {
	metrics.SetControllerElector(nil)
	t.Cleanup(func() { metrics.SetControllerElector(nil) })
	obs := &recordingDataPathObserver{}
	rt := &daemonRuntime{
		cfg:           dataPathConfig(common.ObservationSourceDataPath, true),
		serverId:      0,
		metrics:       NewMetricsCollector(),
		orderObserver: obs,
	}
	job := &replicationJob{
		rt:      rt,
		mode:    common.ReplicationChain,
		meta:    common.FileMetadata{Size: 4096},
		tracker: &forwardTracker{},
	}
	if !job.finalize(time.Now().Add(-time.Millisecond)) {
		t.Fatal("expected finalize success")
	}
	if obs.count() != 1 {
		t.Fatalf("expected one observation, got %d", obs.count())
	}
	got := obs.results[0]
	if obs.modes[0] != common.ReplicationChain || !got.Success || got.Bytes != 4096 || got.LatencyNs <= 0 {
		t.Fatalf("unexpected data-path observation: mode=%d result=%+v", obs.modes[0], got)
	}

	fail := &replicationJob{
		rt:      rt,
		mode:    common.ReplicationSplay,
		meta:    common.FileMetadata{Size: 512},
		tracker: &forwardTracker{},
	}
	fail.tracker.fail()
	if fail.finalize(time.Now().Add(-time.Millisecond)) {
		t.Fatal("expected finalize failure")
	}
	if obs.count() != 2 || obs.results[1].Success || obs.modes[1] != common.ReplicationSplay || obs.results[1].Bytes != 512 {
		t.Fatalf("unexpected failure observation: modes=%v results=%+v", obs.modes, obs.results)
	}
}

func TestFinalizeSkipsObservationByPolicyAndMode(t *testing.T) {
	metrics.SetControllerElector(nil)
	t.Cleanup(func() { metrics.SetControllerElector(nil) })

	cases := []struct {
		name     string
		cfg      common.Configuration
		serverID int
		mode     int
	}{
		{name: "disabled", cfg: dataPathConfig(common.ObservationSourceDataPath, false), mode: common.ReplicationChain},
		{name: "control_plane default", cfg: dataPathConfig(common.ObservationSourceControlPlane, true), mode: common.ReplicationChain},
		{name: "primary splay excluded", cfg: dataPathConfig(common.ObservationSourceDataPath, true), mode: common.ReplicationPrimarySplay},
		{name: "none excluded", cfg: dataPathConfig(common.ObservationSourceDataPath, true), mode: common.ReplicationNone},
		{name: "non-controller node", cfg: dataPathConfig(common.ObservationSourceDataPath, true), serverID: 1, mode: common.ReplicationChain},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			obs := &recordingDataPathObserver{}
			rt := &daemonRuntime{cfg: tc.cfg, serverId: tc.serverID, metrics: NewMetricsCollector(), orderObserver: obs}
			job := &replicationJob{rt: rt, mode: tc.mode, meta: common.FileMetadata{Size: 16}, tracker: &forwardTracker{}}
			job.finalize(time.Now())
			if obs.count() != 0 {
				t.Fatalf("expected no observation, got %d", obs.count())
			}
		})
	}
}

func TestDataPathObserverAdapterFeedsPublishedTracker(t *testing.T) {
	metrics.SetControllerElector(nil)
	t.Cleanup(func() { metrics.SetControllerElector(nil) })
	tr := replication_order.NewTracker([]int{common.ReplicationChain}, 0.5, 1, replication_order.DefaultWeights)
	reorderer := replication_order.NewReorderer(tr, 0)
	replication_order.SetExportSnapshot(reorderer)
	t.Cleanup(func() { replication_order.SetExportSnapshot(nil) })

	rt := &daemonRuntime{
		cfg:           dataPathConfig(common.ObservationSourceDataPath, true),
		serverId:      0,
		metrics:       NewMetricsCollector(),
		orderObserver: replicationOrderDataPathObserver{},
	}
	job := &replicationJob{rt: rt, mode: common.ReplicationChain, meta: common.FileMetadata{Size: 32}, tracker: &forwardTracker{}}
	job.finalize(time.Now().Add(-time.Millisecond))
	st := tr.Stats(common.ReplicationChain)
	if st == nil || st.Samples != 1 {
		t.Fatalf("expected adapter to observe one sample, got %+v", st)
	}
}

func TestDowngradeExternalModeUsesDynamicOrder(t *testing.T) {
	tr := replication_order.NewTracker(
		[]int{common.ReplicationPrimarySplay, common.ReplicationSplay, common.ReplicationChain},
		1.0, 1, replication_order.DefaultWeights,
	)
	// Scores: PrimarySplay fastest, Chain middle, Splay slowest.
	tr.Observe(common.ReplicationPrimarySplay, replication_order.ModeResult{Success: true, LatencyNs: 1})
	tr.Observe(common.ReplicationChain, replication_order.ModeResult{Success: true, LatencyNs: 10})
	tr.Observe(common.ReplicationSplay, replication_order.ModeResult{Success: true, LatencyNs: 100})
	reorderer := replication_order.NewReorderer(tr, 0)
	replication_order.SetExportSnapshot(reorderer)
	t.Cleanup(func() { replication_order.SetExportSnapshot(nil) })

	cfg := common.Configuration{
		Global: common.ConfigurationGlobal{
			ReplicationOrder:           []int{common.ReplicationPrimarySplay, common.ReplicationSplay, common.ReplicationChain},
			ClientSideReplicationModes: []int{common.ReplicationPrimarySplay},
		},
		ReplicationOrder: common.ConfigurationReplicationOrder{
			Enabled:                true,
			ObservationSource:      common.ObservationSourceControlPlane,
			UnmeasuredLatencyPrior: 0.5,
		},
	}
	rt := &daemonRuntime{cfg: cfg}
	if got := rt.downgradeExternalMode(common.ReplicationPrimarySplay); got != common.ReplicationChain {
		t.Fatalf("expected dynamic downgrade to Chain(1), got %d", got)
	}

	cfg.ReplicationOrder.Enabled = false
	rt.cfg = cfg
	if got := rt.downgradeExternalMode(common.ReplicationPrimarySplay); got != common.ReplicationSplay {
		t.Fatalf("disabled feature must use static order Splay(2), got %d", got)
	}

	replication_order.SetExportSnapshot(nil)
	cfg.ReplicationOrder.Enabled = true
	rt.cfg = cfg
	if got := rt.downgradeExternalMode(common.ReplicationPrimarySplay); got != common.ReplicationSplay {
		t.Fatalf("missing dynamic snapshot must fall back to static Splay(2), got %d", got)
	}
}
