package server

import (
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/metrics"
	"github.com/alsotoes/momo/src/replication_order"
)

func TestIngestModeSkipsContextualRoutingForPeerForwards(t *testing.T) {
	tr := replication_order.NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, replication_order.Weights{Latency: 1}, replication_order.WithSizeBuckets([]int64{1024}))
	tr.Observe(common.ReplicationChain, replication_order.ModeResult{Success: true, LatencyNs: 100, SizeBytes: 4096})
	tr.Observe(common.ReplicationSplay, replication_order.ModeResult{Success: true, LatencyNs: 10, SizeBytes: 4096})
	reorderer := replication_order.NewReorderer(tr, 0)
	replication_order.SetExportSnapshot(reorderer)
	t.Cleanup(func() { replication_order.SetExportSnapshot(nil) })

	cfg := common.Configuration{ReplicationOrder: common.ConfigurationReplicationOrder{Enabled: true, SizeBuckets: []int64{1024}}}
	rt := &daemonRuntime{cfg: cfg}
	if got := rt.ingestMode(&daemonComm{peer: true}, common.ReplicationChain, 4096); got != common.ReplicationChain {
		t.Fatalf("peer forward must keep negotiated Chain, got %d", got)
	}
	if got := rt.ingestMode(&daemonComm{peer: false}, common.ReplicationChain, 4096); got != common.ReplicationSplay {
		t.Fatalf("primary upload must route by size bucket, got %d", got)
	}
	if got := rt.ingestMode(nil, common.ReplicationChain, 4096); got != common.ReplicationChain {
		t.Fatalf("nil communicator must keep negotiated mode, got %d", got)
	}
}

func TestFinalizeSkipsObservationForPeerHops(t *testing.T) {
	metrics.SetControllerElector(nil)
	t.Cleanup(func() { metrics.SetControllerElector(nil) })
	cfg := feedbackConfig(common.ReplicationOrderModeAuto, common.ObservationSourceDataPath)
	cfg.ReplicationOrder.NodeLocalObservation = true

	obs := &recordingDataPathObserver{}
	rt := &daemonRuntime{cfg: cfg, serverId: 1, metrics: NewMetricsCollector(), orderObserver: obs}
	peerJob := &replicationJob{
		rt: rt, comm: &daemonComm{peer: true}, mode: common.ReplicationChain,
		meta: common.FileMetadata{Size: 4096}, tracker: &forwardTracker{},
	}
	peerJob.finalize(time.Now().Add(-time.Millisecond))
	if obs.count() != 0 {
		t.Fatalf("peer hop must not record observation, got %d", obs.count())
	}

	primaryJob := &replicationJob{
		rt: rt, comm: &daemonComm{peer: false}, mode: common.ReplicationChain,
		meta: common.FileMetadata{Size: 4096}, tracker: &forwardTracker{},
	}
	primaryJob.finalize(time.Now().Add(-time.Millisecond))
	if obs.count() != 1 {
		t.Fatalf("primary upload must record observation, got %d", obs.count())
	}
}

func TestRecordUploadFeedbackHonorsNodeLocalObservation(t *testing.T) {
	metrics.SetControllerElector(nil)
	t.Cleanup(func() { metrics.SetControllerElector(nil) })

	obs := &recordingDataPathObserver{}
	cfg := feedbackConfig(common.ReplicationOrderModeAuto, common.ObservationSourceDataPath)
	cfg.ReplicationOrder.NodeLocalObservation = true
	rt := &daemonRuntime{cfg: cfg, serverId: 1, metrics: NewMetricsCollector(), orderObserver: obs}
	if err := rt.RecordUploadFeedback(validFeedback()); err != nil {
		t.Fatalf("non-controller local feedback: %v", err)
	}
	if obs.count() != 1 {
		t.Fatalf("expected local feedback recorded when NodeLocalObservation=true, got %d", obs.count())
	}

	cfg.ReplicationOrder.NodeLocalObservation = false
	rt.cfg = cfg
	if err := rt.RecordUploadFeedback(validFeedback()); err != nil {
		t.Fatalf("ignored feedback should not error: %v", err)
	}
	if obs.count() != 1 {
		t.Fatalf("non-controller must drop feedback when NodeLocalObservation=false, got %d", obs.count())
	}
}
