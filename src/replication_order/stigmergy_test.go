package replication_order

import (
	"math"
	"reflect"
	"testing"

	"github.com/alsotoes/momo/src/common"
)

func TestTrackerDecayMovesTowardNeutral(t *testing.T) {
	tr := NewTracker([]int{common.ReplicationChain}, 1.0, 4, Weights{Success: 0.4, Latency: 0.3, Throughput: 0.2, Error: 0.1})
	for i := 0; i < 8; i++ {
		tr.Observe(common.ReplicationChain, ModeResult{Success: false, LatencyNs: 100, Bytes: 10})
	}
	before := tr.Stats(common.ReplicationChain)
	tr.Decay(0.5)
	after := tr.Stats(common.ReplicationChain)
	if after.Samples >= before.Samples {
		t.Fatalf("samples did not shrink: before=%d after=%d", before.Samples, after.Samples)
	}
	if after.SuccessRate <= before.SuccessRate || after.SuccessRate >= 0.5 {
		t.Fatalf("success rate did not move toward neutral: before=%v after=%v", before.SuccessRate, after.SuccessRate)
	}
	if after.ErrorRate >= before.ErrorRate || after.ErrorRate <= 0.5 {
		t.Fatalf("error rate did not move toward neutral: before=%v after=%v", before.ErrorRate, after.ErrorRate)
	}
	tr.Decay(0)
	if got := tr.Stats(common.ReplicationChain); !reflect.DeepEqual(got, after) {
		t.Fatalf("zero factor changed stats")
	}
}

func TestTrackerMergeModeDigestsWeighted(t *testing.T) {
	tr := NewTracker([]int{common.ReplicationChain}, 0.5, 1, Weights{Success: 1})
	tr.Observe(common.ReplicationChain, ModeResult{Success: true})
	tr.MergeModeDigests([]ModeDigest{{
		Mode: common.ReplicationChain, SuccessRate: 0.0, ErrorRate: 1.0, LatencyNs: 50, Samples: 3,
	}, {Mode: common.ReplicationChain, Samples: 0}})
	st := tr.Stats(common.ReplicationChain)
	if st.Samples != 4 {
		t.Fatalf("samples = %d, want 4", st.Samples)
	}
	if math.Abs(st.SuccessRate-0.125) > 1e-9 || math.Abs(st.ErrorRate-0.75) > 1e-9 {
		t.Fatalf("unexpected merged rates: %+v", st)
	}
}

func TestTrackerSizeBucketOrdering(t *testing.T) {
	tr := NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, Weights{Latency: 1}, WithSizeBuckets([]int64{1024}))
	tr.Observe(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 10, SizeBytes: 100})
	tr.Observe(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 100, SizeBytes: 4096})
	tr.Observe(common.ReplicationSplay, ModeResult{Success: true, LatencyNs: 100, SizeBytes: 100})
	tr.Observe(common.ReplicationSplay, ModeResult{Success: true, LatencyNs: 10, SizeBytes: 4096})
	if got := tr.OrderForSize(100); got[0] != common.ReplicationChain {
		t.Fatalf("small bucket order = %v", got)
	}
	if got := tr.OrderForSize(4096); got[0] != common.ReplicationSplay {
		t.Fatalf("large bucket order = %v", got)
	}
	// No thresholds: size queries fall back to global order.
	plain := NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, Weights{Latency: 1})
	plain.Observe(common.ReplicationSplay, ModeResult{Success: true, LatencyNs: 1})
	if got := plain.OrderForSize(9999); got[0] != common.ReplicationSplay {
		t.Fatalf("fallback order = %v", got)
	}
}

func TestLocalDigestCapAndMirror(t *testing.T) {
	tr := NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, DefaultWeights)
	tr.Observe(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 10, Bytes: 100})
	r := NewReorderer(tr, 0)
	SetExportSnapshot(r)
	t.Cleanup(func() { SetExportSnapshot(nil) })
	digest := LocalDigest()
	if len(digest) != 2 || digest[0].Mode != common.ReplicationChain || digest[0].Samples != 1 {
		t.Fatalf("unexpected digest: %+v", digest)
	}
	SetExportSnapshot(nil)
	if got := LocalDigest(); len(got) != 0 {
		t.Fatalf("expected empty digest without snapshot, got %+v", got)
	}
}
