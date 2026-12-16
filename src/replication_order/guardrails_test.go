package replication_order

import (
	"reflect"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

func TestReordererHysteresisBlocksSmallGain(t *testing.T) {
	tr := NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, Weights{Latency: 1})
	r := NewReorderer(tr, 0, WithReorderMinScoreDelta(0.1))

	tr.Observe(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 100})
	tr.Observe(common.ReplicationSplay, ModeResult{Success: true, LatencyNs: 200})
	if got := r.Order(); !reflect.DeepEqual(got, []int{common.ReplicationChain, common.ReplicationSplay}) {
		t.Fatalf("initial order = %v", got)
	}

	tr.Observe(common.ReplicationSplay, ModeResult{Success: true, LatencyNs: 99})
	if got := r.Order(); !reflect.DeepEqual(got, []int{common.ReplicationChain, common.ReplicationSplay}) {
		t.Fatalf("sub-margin change must be blocked: %v", got)
	}

	tr.Observe(common.ReplicationSplay, ModeResult{Success: true, LatencyNs: 40})
	if got := r.Order(); !reflect.DeepEqual(got, []int{common.ReplicationSplay, common.ReplicationChain}) {
		t.Fatalf("large gain should overtake: %v", got)
	}
}

func TestReordererCircuitBreakerLimitsChanges(t *testing.T) {
	tr := NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, Weights{Latency: 1})
	r := NewReorderer(tr, 0, WithReorderMaxChanges(1, time.Minute))

	tr.Observe(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 200})
	tr.Observe(common.ReplicationSplay, ModeResult{Success: true, LatencyNs: 100})
	if got := r.Order(); !reflect.DeepEqual(got, []int{common.ReplicationSplay, common.ReplicationChain}) {
		t.Fatalf("first change should accept: %v", got)
	}
	before := OrderChangesTotal()
	tr.Observe(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 50})
	if got := r.Order(); !reflect.DeepEqual(got, []int{common.ReplicationSplay, common.ReplicationChain}) {
		t.Fatalf("second change inside window must be blocked: %v", got)
	}
	if OrderChangesTotal() != before {
		t.Fatalf("blocked change must not increment counter")
	}
}
