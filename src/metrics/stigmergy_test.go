package metrics

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/replication_order"
)

func TestControllerAggregatesPeerDigestsOncePerSnapshot(t *testing.T) {
	tr := replication_order.NewTracker([]int{common.ReplicationChain}, 1.0, 1, replication_order.Weights{Success: 1})
	reorderer := replication_order.NewReorderer(tr, 0)
	digest := []replication_order.PeerModeDigest{{
		PeerID: 2, UpdatedUnixNano: 100,
		Entries: []replication_order.ModeDigest{{Mode: common.ReplicationChain, SuccessRate: 1, Samples: 2}},
	}}
	SetPeerDigestSource(func() []replication_order.PeerModeDigest { return digest })
	t.Cleanup(func() { SetPeerDigestSource(nil) })
	c := &metricsController{
		cfg:     common.Configuration{ReplicationOrder: common.ConfigurationReplicationOrder{Enabled: true, GossipAggregation: true}},
		tracker: reorderer, peerSeen: map[int32]int64{},
	}
	c.aggregatePeerDigests()
	c.aggregatePeerDigests()
	if st := tr.Stats(common.ReplicationChain); st == nil || st.Samples != 2 {
		t.Fatalf("unchanged digest must merge once: %+v", st)
	}
	digest[0].UpdatedUnixNano = 200
	digest[0].Entries[0].Samples = 2
	c.aggregatePeerDigests()
	if st := tr.Stats(common.ReplicationChain); st == nil || st.Samples != 2 {
		t.Fatalf("same cumulative samples must add no delta: %+v", st)
	}
	digest[0].UpdatedUnixNano = 300
	digest[0].Entries[0].Samples = 3
	c.aggregatePeerDigests()
	if st := tr.Stats(common.ReplicationChain); st == nil || st.Samples != 3 {
		t.Fatalf("delta aggregation must grow by one: %+v", st)
	}

	// Counter reset: peer restarted with 1 sample; treat as new snapshot delta.
	digest[0].UpdatedUnixNano = 400
	digest[0].Entries[0].Samples = 1
	c.aggregatePeerDigests()
	if st := tr.Stats(common.ReplicationChain); st == nil || st.Samples != 4 {
		t.Fatalf("reset delta should add 1: %+v", st)
	}

	c.cfg.ReplicationOrder.GossipAggregation = false
	digest[0].UpdatedUnixNano = 500
	c.aggregatePeerDigests()
	if st := tr.Stats(common.ReplicationChain); st.Samples != 4 {
		t.Fatalf("disabled aggregation changed stats: %+v", st)
	}
}

func TestControllerDecayInterval(t *testing.T) {
	tr := replication_order.NewTracker([]int{common.ReplicationChain}, 1.0, 1, replication_order.DefaultWeights)
	for i := 0; i < 4; i++ {
		tr.Observe(common.ReplicationChain, replication_order.ModeResult{Success: false, LatencyNs: 100})
	}
	reorderer := replication_order.NewReorderer(tr, 0)
	time.Sleep(3 * time.Millisecond)
	now := time.Now()
	c := &metricsController{
		tracker: reorderer, decayEvery: time.Millisecond, decayFactor: 0.5, lastDecay: now.Add(-2 * time.Second),
	}
	c.applyDecay(now)
	if st := tr.Stats(common.ReplicationChain); st.Samples >= 4 {
		t.Fatalf("decay did not run for idle mode: %+v", st)
	}
	before := tr.Stats(common.ReplicationChain).Samples
	c.applyDecay(now)
	if after := tr.Stats(common.ReplicationChain).Samples; after != before {
		t.Fatalf("decay ran inside interval: %d -> %d", before, after)
	}
}

func TestControllerMaybePersist(t *testing.T) {
	store, err := replication_order.OpenStore(filepath.Join(t.TempDir(), "ro.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	tr := replication_order.NewTracker([]int{common.ReplicationChain}, 1.0, 1, replication_order.DefaultWeights)
	tr.Observe(common.ReplicationChain, replication_order.ModeResult{Success: true, LatencyNs: 50})
	reorderer := replication_order.NewReorderer(tr, 0)
	now := time.Now()
	c := &metricsController{
		tracker: reorderer, persistStore: store, persistEvery: time.Second, lastPersist: now.Add(-2 * time.Second),
	}
	c.maybePersist(now)
	stats, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(stats) != 1 || stats[0].Mode != common.ReplicationChain || stats[0].Samples != 1 {
		t.Fatalf("unexpected persisted stats: %+v", stats)
	}
	c.maybePersist(now.Add(100 * time.Millisecond))
	if c.lastPersist.Equal(now.Add(100 * time.Millisecond)) {
		t.Fatal("persist ran inside interval")
	}
}
