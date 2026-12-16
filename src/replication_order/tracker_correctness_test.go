package replication_order

import (
	"math"
	"testing"

	"github.com/alsotoes/momo/src/common"
)

func TestApplyConstraintsPermutationsKeepNoneLast(t *testing.T) {
	modes := []int{common.ReplicationNone, common.ReplicationChain, common.ReplicationSplay, common.ReplicationPrimarySplay}
	var permute func([]int, int)
	var orders [][]int
	permute = func(a []int, i int) {
		if i == len(a) {
			orders = append(orders, append([]int(nil), a...))
			return
		}
		for j := i; j < len(a); j++ {
			a[i], a[j] = a[j], a[i]
			permute(a, i+1)
			a[i], a[j] = a[j], a[i]
		}
	}
	permute(append([]int(nil), modes...), 0)
	if len(orders) != 24 {
		t.Fatalf("expected 24 permutations, got %d", len(orders))
	}
	for _, order := range orders {
		got := applyConstraints(order)
		if got[len(got)-1] != common.ReplicationNone {
			t.Fatalf("None must be last for input %v, got %v", order, got)
		}
		for _, m := range got[:len(got)-1] {
			if m == common.ReplicationNone {
				t.Fatalf("unexpected None before end for input %v, got %v", order, got)
			}
		}
	}
}

func TestApplyConstraintsPrimarySplayBeforeNone(t *testing.T) {
	got := applyConstraints([]int{common.ReplicationChain, common.ReplicationNone, common.ReplicationPrimarySplay})
	if len(got) != 3 || got[0] != common.ReplicationChain || got[1] != common.ReplicationPrimarySplay || got[2] != common.ReplicationNone {
		t.Fatalf("expected [Chain PrimarySplay None], got %v", got)
	}
}

func TestTrackerOrderWithPrimarySplayAndNone(t *testing.T) {
	tr := NewTracker([]int{common.ReplicationChain, common.ReplicationNone, common.ReplicationPrimarySplay}, 1.0, 1, DefaultWeights)
	tr.Observe(common.ReplicationNone, ModeResult{Success: true, LatencyNs: 1, Bytes: 1 << 30})
	tr.Observe(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 1000})
	tr.Observe(common.ReplicationPrimarySplay, ModeResult{Success: true, LatencyNs: 1000})
	order := tr.Order()
	if order[len(order)-1] != common.ReplicationNone {
		t.Fatalf("None must not precede PrimarySplay: %v", order)
	}
}

func TestTrackerThroughputIsBytesPerSecond(t *testing.T) {
	tr := NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, Weights{Throughput: 1})
	tr.Observe(common.ReplicationChain, ModeResult{Success: true, Bytes: 512 << 10, LatencyNs: int64(10 * 1e9)})
	tr.Observe(common.ReplicationSplay, ModeResult{Success: true, Bytes: 64 << 10, LatencyNs: int64(100 * 1e6)})
	chain := tr.Stats(common.ReplicationChain)
	splay := tr.Stats(common.ReplicationSplay)
	if chain == nil || splay == nil {
		t.Fatal("expected stats for both modes")
	}
	if math.Abs(chain.Throughput-float64(512<<10)/10.0) > 0.001 {
		t.Fatalf("expected chain throughput in bytes/sec, got %v", chain.Throughput)
	}
	if math.Abs(splay.Throughput-float64(64<<10)/0.1) > 0.001 {
		t.Fatalf("expected splay throughput in bytes/sec, got %v", splay.Throughput)
	}
	if splay.Score <= chain.Score {
		t.Fatalf("faster small write must outrank slower large write: chain=%v splay=%v", chain.Score, splay.Score)
	}
}

func TestTrackerUnmeasuredLatencyPrior(t *testing.T) {
	tr := NewTracker([]int{common.ReplicationChain}, 1.0, 1, Weights{Latency: 1})
	tr.Observe(common.ReplicationChain, ModeResult{Success: true})
	if got := tr.Score(common.ReplicationChain); math.Abs(got-0.5) > 1e-9 {
		t.Fatalf("expected default neutral prior 0.5, got %v", got)
	}

	custom := NewTracker([]int{common.ReplicationChain}, 1.0, 1, Weights{Latency: 1}, WithUnmeasuredLatencyPrior(0.25))
	custom.Observe(common.ReplicationChain, ModeResult{Success: true})
	if got := custom.Score(common.ReplicationChain); math.Abs(got-0.25) > 1e-9 {
		t.Fatalf("expected configured prior 0.25, got %v", got)
	}
}

func TestTrackerLatencyP99Decays(t *testing.T) {
	tr := NewTracker([]int{common.ReplicationChain}, 0.5, 1, DefaultWeights)
	tr.Observe(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 1000})
	first := tr.Stats(common.ReplicationChain).LatencyP99
	if first <= 0 {
		t.Fatalf("expected positive p99 after first sample, got %d", first)
	}
	tr.Observe(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 100})
	second := tr.Stats(common.ReplicationChain).LatencyP99
	if second >= first {
		t.Fatalf("expected p99 to decay after lower sample: first=%d second=%d", first, second)
	}
	if second <= 0 {
		t.Fatalf("expected positive p99, got %d", second)
	}
}

func TestTrackerRecomputesBestExtremaDynamically(t *testing.T) {
	tr := NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, Weights{Latency: 1})
	tr.Observe(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 100})
	tr.Observe(common.ReplicationSplay, ModeResult{Success: true, LatencyNs: 200})
	if got := tr.Score(common.ReplicationSplay); math.Abs(got-0.5) > 1e-9 {
		t.Fatalf("expected Splay latency score 0.5 before shift, got %v", got)
	}
	tr.Observe(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 1000})
	if got := tr.Score(common.ReplicationSplay); math.Abs(got-1.0) > 1e-9 {
		t.Fatalf("expected Splay latency score 1.0 after shift, got %v", got)
	}
	if got := tr.Score(common.ReplicationChain); math.Abs(got-0.2) > 1e-9 {
		t.Fatalf("expected Chain latency score 0.2 after shift, got %v", got)
	}

	tp := NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, Weights{Throughput: 1})
	tp.Observe(common.ReplicationChain, ModeResult{Success: true, Bytes: 1000, LatencyNs: int64(1e9)})
	tp.Observe(common.ReplicationSplay, ModeResult{Success: true, Bytes: 2000, LatencyNs: int64(1e9)})
	tp.Observe(common.ReplicationSplay, ModeResult{Success: true, Bytes: 500, LatencyNs: int64(1e9)})
	if got := tp.Score(common.ReplicationChain); math.Abs(got-1.0) > 1e-9 {
		t.Fatalf("expected Chain throughput score 1.0 after shift, got %v", got)
	}
	if got := tp.Score(common.ReplicationSplay); math.Abs(got-0.5) > 1e-9 {
		t.Fatalf("expected Splay throughput score 0.5 after shift, got %v", got)
	}
}
