package replication_order

import (
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

func TestDecayIdleOnlyTouchesIdleModes(t *testing.T) {
	tr := NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, DefaultWeights)
	for i := 0; i < 4; i++ {
		tr.Observe(common.ReplicationChain, ModeResult{Success: false, LatencyNs: 100})
	}
	tr.Observe(common.ReplicationSplay, ModeResult{Success: false, LatencyNs: 100})
	now := time.Now()
	// Make Splay active (observed now); Chain idle for an hour.
	tr.mu.Lock()
	tr.stats[common.ReplicationChain].LastUpdated = now.Add(-time.Hour)
	tr.bucketStats = nil
	tr.mu.Unlock()
	tr.Observe(common.ReplicationChain, ModeResult{Success: false, LatencyNs: 100})
	// re-mark Chain idle after observe refresh (simulating traffic stopped)
	tr.mu.Lock()
	tr.stats[common.ReplicationChain].LastUpdated = now.Add(-time.Hour)
	tr.stats[common.ReplicationSplay].LastUpdated = now
	tr.mu.Unlock()
	chainBefore := tr.Stats(common.ReplicationChain)
	splayBefore := tr.Stats(common.ReplicationSplay)
	tr.DecayIdleAt(0.5, time.Minute, now)
	chainAfter := tr.Stats(common.ReplicationChain)
	splayAfter := tr.Stats(common.ReplicationSplay)
	if chainAfter.Samples >= chainBefore.Samples {
		t.Fatalf("idle Chain should decay: before=%+v after=%+v", chainBefore, chainAfter)
	}
	if splayAfter.Samples != splayBefore.Samples || splayAfter.SuccessRate != splayBefore.SuccessRate || splayAfter.ErrorRate != splayBefore.ErrorRate {
		t.Fatalf("active Splay must not decay: before=%+v after=%+v", splayBefore, splayAfter)
	}
}

func TestExportOrderForSize(t *testing.T) {
	tr := NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, Weights{Latency: 1}, WithSizeBuckets([]int64{1024}))
	tr.Observe(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 10, SizeBytes: 100})
	tr.Observe(common.ReplicationSplay, ModeResult{Success: true, LatencyNs: 100, SizeBytes: 100})
	tr.Observe(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 100, SizeBytes: 4096})
	tr.Observe(common.ReplicationSplay, ModeResult{Success: true, LatencyNs: 10, SizeBytes: 4096})
	r := NewReorderer(tr, 0)
	SetExportSnapshot(r)
	t.Cleanup(func() { SetExportSnapshot(nil) })
	if got := OrderForSize(100); len(got) == 0 || got[0] != common.ReplicationChain {
		t.Fatalf("small OrderForSize = %v", got)
	}
	if got := OrderForSize(4096); len(got) == 0 || got[0] != common.ReplicationSplay {
		t.Fatalf("large OrderForSize = %v", got)
	}
	SetExportSnapshot(nil)
	if got := OrderForSize(100); got != nil {
		t.Fatalf("expected nil without snapshot, got %v", got)
	}
}
