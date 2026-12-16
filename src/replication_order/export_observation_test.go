package replication_order

import (
	"reflect"
	"testing"

	"github.com/alsotoes/momo/src/common"
)

func TestObserveDataPathUpdatesPublishedTracker(t *testing.T) {
	SetExportSnapshot(nil)
	ObserveDataPath(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 1000, Bytes: 4096})

	tr := NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 0.5, 1, DefaultWeights)
	r := NewReorderer(tr, 0)
	SetExportSnapshot(r)
	t.Cleanup(func() { SetExportSnapshot(nil) })

	ObserveDataPath(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 1000, Bytes: 4096})
	st := tr.Stats(common.ReplicationChain)
	if st == nil || st.Samples != 1 || st.Throughput <= 0 {
		t.Fatalf("expected one data-path sample, got %+v", st)
	}
}

func TestActiveOrderReturnsPublishedOrder(t *testing.T) {
	SetExportSnapshot(nil)
	if _, ok := ActiveOrder(); ok {
		t.Fatal("expected no active order without a snapshot")
	}

	tr := NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 0.5, 1, DefaultWeights)
	r := NewReorderer(tr, 0)
	SetExportSnapshot(r)
	t.Cleanup(func() { SetExportSnapshot(nil) })

	order, ok := ActiveOrder()
	if !ok {
		t.Fatal("expected active order")
	}
	if !reflect.DeepEqual(order, []int{common.ReplicationChain, common.ReplicationSplay}) {
		t.Fatalf("unexpected active order: %v", order)
	}
	order[0] = common.ReplicationNone
	again, _ := ActiveOrder()
	if again[0] != common.ReplicationChain {
		t.Fatalf("ActiveOrder must return a copy, got %v", again)
	}
}
