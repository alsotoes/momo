package server

import (
	"bytes"
	"log"
	"strings"
	"testing"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/metrics"
	"github.com/alsotoes/momo/src/replication_order"
)

func TestContextualModeRoutesBySizeBuckets(t *testing.T) {
	tr := replication_order.NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, replication_order.Weights{Latency: 1}, replication_order.WithSizeBuckets([]int64{1024}))
	tr.Observe(common.ReplicationChain, replication_order.ModeResult{Success: true, LatencyNs: 10, SizeBytes: 100})
	tr.Observe(common.ReplicationSplay, replication_order.ModeResult{Success: true, LatencyNs: 100, SizeBytes: 100})
	tr.Observe(common.ReplicationChain, replication_order.ModeResult{Success: true, LatencyNs: 100, SizeBytes: 4096})
	tr.Observe(common.ReplicationSplay, replication_order.ModeResult{Success: true, LatencyNs: 10, SizeBytes: 4096})
	r := replication_order.NewReorderer(tr, 0)
	replication_order.SetExportSnapshot(r)
	t.Cleanup(func() { replication_order.SetExportSnapshot(nil) })

	cfg := common.Configuration{ReplicationOrder: common.ConfigurationReplicationOrder{Enabled: true, SizeBuckets: []int64{1024}}}
	rt := &daemonRuntime{cfg: cfg}
	if got := rt.contextualMode(common.ReplicationChain, 100); got != common.ReplicationChain {
		t.Fatalf("small payload mode = %d", got)
	}
	if got := rt.contextualMode(common.ReplicationChain, 4096); got != common.ReplicationSplay {
		t.Fatalf("large payload mode = %d", got)
	}
	if got := rt.contextualMode(common.ReplicationPrimarySplay, 4096); got != common.ReplicationPrimarySplay {
		t.Fatalf("client-driven mode must be unchanged, got %d", got)
	}
	cfg.ReplicationOrder.SizeBuckets = nil
	rt.cfg = cfg
	if got := rt.contextualMode(common.ReplicationChain, 4096); got != common.ReplicationChain {
		t.Fatalf("no buckets must keep negotiated mode, got %d", got)
	}
	cfg.ReplicationOrder.Enabled = false
	cfg.ReplicationOrder.SizeBuckets = []int64{1024}
	rt.cfg = cfg
	if got := rt.contextualMode(common.ReplicationChain, 4096); got != common.ReplicationChain {
		t.Fatalf("disabled ordering must keep negotiated mode, got %d", got)
	}
}

func TestContextualModePrimarySplayLogsIgnoredBucketsOnce(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(old) })

	cfg := common.Configuration{ReplicationOrder: common.ConfigurationReplicationOrder{Enabled: true, SizeBuckets: []int64{1024}}}
	rt := &daemonRuntime{cfg: cfg}
	for i := 0; i < 3; i++ {
		if got := rt.contextualMode(common.ReplicationPrimarySplay, 4096); got != common.ReplicationPrimarySplay {
			t.Fatalf("PrimarySplay mode must be unchanged, got %d", got)
		}
	}
	if got := strings.Count(buf.String(), "size_buckets"); got != 1 {
		t.Fatalf("expected exactly one size_buckets audit line, got %d in %q", got, buf.String())
	}
}

func TestContextualModeChainDoesNotLogPrimarySplayWarning(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(old) })

	tr := replication_order.NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, replication_order.Weights{Latency: 1}, replication_order.WithSizeBuckets([]int64{1024}))
	tr.Observe(common.ReplicationChain, replication_order.ModeResult{Success: true, LatencyNs: 10, SizeBytes: 100})
	tr.Observe(common.ReplicationSplay, replication_order.ModeResult{Success: true, LatencyNs: 100, SizeBytes: 100})
	tr.Observe(common.ReplicationChain, replication_order.ModeResult{Success: true, LatencyNs: 100, SizeBytes: 4096})
	tr.Observe(common.ReplicationSplay, replication_order.ModeResult{Success: true, LatencyNs: 10, SizeBytes: 4096})
	r := replication_order.NewReorderer(tr, 0)
	replication_order.SetExportSnapshot(r)
	t.Cleanup(func() { replication_order.SetExportSnapshot(nil) })

	cfg := common.Configuration{ReplicationOrder: common.ConfigurationReplicationOrder{Enabled: true, SizeBuckets: []int64{1024}}}
	rt := &daemonRuntime{cfg: cfg}
	if got := rt.contextualMode(common.ReplicationChain, 4096); got != common.ReplicationSplay {
		t.Fatalf("large Chain should route to Splay, got %d", got)
	}
	if strings.Contains(buf.String(), "size_buckets") {
		t.Fatalf("server-side routing must not log PrimarySplay warning: %q", buf.String())
	}
}

func TestNodeLocalObservationSamplingStillApplies(t *testing.T) {
	metrics.SetControllerElector(nil)
	t.Cleanup(func() { metrics.SetControllerElector(nil) })
	obs := &recordingDataPathObserver{}
	cfg := feedbackConfig(common.ReplicationOrderModeAuto, common.ObservationSourceDataPath)
	cfg.ReplicationOrder.NodeLocalObservation = true
	cfg.ReplicationOrder.SampleEveryN = 2
	rt := &daemonRuntime{cfg: cfg, serverId: 2, metrics: NewMetricsCollector(), orderObserver: obs}
	for i := 0; i < 4; i++ {
		rt.observeDataPath(common.ReplicationSplay, replication_order.ModeResult{Success: true})
	}
	if obs.count() != 2 {
		t.Fatalf("expected 2 sampled observations, got %d", obs.count())
	}
}
