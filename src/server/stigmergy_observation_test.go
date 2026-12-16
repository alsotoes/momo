package server

import (
	"testing"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/metrics"
	"github.com/alsotoes/momo/src/p2p"
	"github.com/alsotoes/momo/src/replication_order"
)

func TestNodeLocalObservationRecordsOnNonController(t *testing.T) {
	metrics.SetControllerElector(nil)
	t.Cleanup(func() { metrics.SetControllerElector(nil) })
	obs := &recordingDataPathObserver{}
	cfg := feedbackConfig(common.ReplicationOrderModeAuto, common.ObservationSourceDataPath)
	cfg.ReplicationOrder.NodeLocalObservation = true
	rt := &daemonRuntime{cfg: cfg, serverId: 1, metrics: NewMetricsCollector(), orderObserver: obs}
	rt.observeDataPath(common.ReplicationChain, replication_order.ModeResult{Success: true, LatencyNs: 10, Bytes: 5, SizeBytes: 5})
	if obs.count() != 1 {
		t.Fatalf("expected node-local observation, got %d", obs.count())
	}

	cfg.ReplicationOrder.NodeLocalObservation = false
	rt.cfg = cfg
	rt.observeDataPath(common.ReplicationChain, replication_order.ModeResult{Success: true})
	if obs.count() != 1 {
		t.Fatalf("non-controller without node_local_observation must skip")
	}
}

func TestGossipModeDigestSampler(t *testing.T) {
	tr := replication_order.NewTracker([]int{common.ReplicationChain}, 1.0, 1, replication_order.DefaultWeights)
	tr.Observe(common.ReplicationChain, replication_order.ModeResult{Success: true, LatencyNs: 1000, Bytes: 100})
	r := replication_order.NewReorderer(tr, 0)
	replication_order.SetExportSnapshot(r)
	t.Cleanup(func() { replication_order.SetExportSnapshot(nil) })

	sampler := withGossipModeDigest(func() p2p.PeerLoad {
		return p2p.PeerLoad{DiskUsedPercent: 12, UpdatedUnixNano: 42}
	})
	load := sampler()
	if load.DiskUsedPercent != 12 || load.UpdatedUnixNano != 42 {
		t.Fatalf("base load lost: %+v", load)
	}
	if load.ModeDigestCount != 1 || load.ModeDigest[0].Mode != common.ReplicationChain || load.ModeDigest[0].Samples != 1 {
		t.Fatalf("digest missing: %+v", load)
	}
}

func TestPeerDigestSnapshot(t *testing.T) {
	peer := &p2p.Peer{ID: 2}
	peer.SetLoad(p2p.PeerLoad{
		UpdatedUnixNano: 77, ModeDigestCount: 1,
		ModeDigest: [8]p2p.ModeDigest{{Mode: common.ReplicationSplay, Samples: 3}},
	})
	noLoad := &p2p.Peer{ID: 3}
	out := peerDigestSnapshot([]*p2p.Peer{peer, noLoad})
	if len(out) != 1 || out[0].PeerID != 2 || out[0].UpdatedUnixNano != 77 || len(out[0].Entries) != 1 {
		t.Fatalf("unexpected snapshot: %+v", out)
	}
	if out[0].Entries[0].Mode != common.ReplicationSplay || out[0].Entries[0].Samples != 3 {
		t.Fatalf("unexpected entries: %+v", out[0].Entries)
	}
}
