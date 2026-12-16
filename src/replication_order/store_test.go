package replication_order

import (
	"path/filepath"
	"testing"

	"github.com/alsotoes/momo/src/common"
)

func TestStorePersistAndRestore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "replication_order.db")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	tr := NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, DefaultWeights)
	tr.Observe(common.ReplicationChain, ModeResult{Success: true, LatencyNs: 1000, Bytes: 100})
	if err := store.Save(tr.Snapshot()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = reopened.Close() }()
	stats, err := reopened.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	restored := NewTracker([]int{common.ReplicationChain, common.ReplicationSplay}, 1.0, 1, DefaultWeights)
	restored.Restore(stats)
	got := restored.Stats(common.ReplicationChain)
	if got == nil || got.Samples != 1 || got.LatencyNs != 1000 || got.SuccessRate <= 0 {
		t.Fatalf("unexpected restored stats: %+v", got)
	}
	if sp := restored.Stats(common.ReplicationSplay); sp == nil || sp.Samples != 0 {
		t.Fatalf("unobserved mode unexpectedly persisted: %+v", sp)
	}
}

func TestStoreNilAndEmpty(t *testing.T) {
	var nilStore *Store
	if err := nilStore.Save([]ModeStats{{Mode: 1}}); err != nil {
		t.Fatalf("nil save: %v", err)
	}
	if got, err := nilStore.Load(); err != nil || got != nil {
		t.Fatalf("nil load = %v, %v", got, err)
	}
	if err := nilStore.Close(); err != nil {
		t.Fatalf("nil close: %v", err)
	}
	store, err := OpenStore(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	if err := store.Save(nil); err != nil {
		t.Fatalf("empty save: %v", err)
	}
}
