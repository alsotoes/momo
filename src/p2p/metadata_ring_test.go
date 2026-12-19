package p2p

import (
	"bytes"
	"testing"

	"github.com/alsotoes/momo/src/storage"
)

func TestMetadataRing_Lookup(t *testing.T) {
	nodeIDs := []int32{1, 2, 3, 4, 5}
	ring := NewRing(nodeIDs, 3)

	// Same key should always return same owner
	for i := 0; i < 100; i++ {
		key := "test/file.txt"
		owner := ring.Lookup(key)
		if owner < 1 || owner > 5 {
			t.Errorf("Lookup returned invalid node ID: %d", owner)
		}
	}
}

func TestMetadataRing_Replicas(t *testing.T) {
	nodeIDs := []int32{1, 2, 3, 4, 5}
	ring := NewRing(nodeIDs, 3)

	replicas := ring.Replicas("test/file.txt", 3)
	if len(replicas) != 3 {
		t.Errorf("Expected 3 replicas, got %d: %v", len(replicas), replicas)
	}
	// All replicas should be distinct
	seen := make(map[int32]bool)
	for _, r := range replicas {
		if seen[r] {
			t.Errorf("Duplicate replica: %d", r)
		}
		seen[r] = true
	}
	// All replicas should be valid node IDs
	for _, r := range replicas {
		if r < 1 || r > 5 {
			t.Errorf("Invalid replica node ID: %d", r)
		}
	}
}

func TestMetadataRing_ReplicasExhaustive(t *testing.T) {
	// Test with fewer nodes than M
	nodeIDs := []int32{1, 2}
	ring := NewRing(nodeIDs, 3)

	replicas := ring.Replicas("test/file.txt", 3)
	if len(replicas) != 2 {
		t.Errorf("Expected 2 replicas (limited by node count), got %d: %v", len(replicas), replicas)
	}
}

func TestMetadataRing_UpdateNodes(t *testing.T) {
	nodeIDs := []int32{1, 2, 3}
	ring := NewRing(nodeIDs, 3)

	// Add a node
	ring.UpdateNodes([]int32{1, 2, 3, 4, 5})
	if ring.NodeCount() != 5 {
		t.Errorf("Expected 5 nodes after update, got %d", ring.NodeCount())
	}

	// Remove a node
	ring.UpdateNodes([]int32{1, 2, 3})
	if ring.NodeCount() != 3 {
		t.Errorf("Expected 3 nodes after removal, got %d", ring.NodeCount())
	}
}

func TestMetadataRing_Deterministic(t *testing.T) {
	// Ring should be deterministic for same node set
	nodeIDs := []int32{1, 2, 3, 4, 5}
	ring1 := NewRing(nodeIDs, 3)
	ring2 := NewRing(nodeIDs, 3)

	for i := 0; i < 100; i++ {
		key := "key"
		if ring1.Lookup(key) != ring2.Lookup(key) {
			t.Errorf("Ring not deterministic: %d vs %d", ring1.Lookup(key), ring2.Lookup(key))
		}
	}
}

func TestMetadataRing_ReplicaDistribution(t *testing.T) {
	// Test that replicas are reasonably distributed across different keys
	nodeIDs := []int32{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	ring := NewRing(nodeIDs, 3)

	counts := make(map[int32]int)
	for i := 0; i < 10000; i++ {
		key := "key" + string(rune(i%256)) // Use different keys
		replicas := ring.Replicas(key, 3)
		for _, r := range replicas {
			counts[r]++
		}
	}

	// Each node should get some replicas with 10k different keys
	for _, id := range nodeIDs {
		if counts[id] == 0 {
			t.Errorf("Node %d got zero replicas", id)
		}
	}
}

func TestMetadataRing_ShardKey(t *testing.T) {
	key1 := ShardKey("test/file.txt")
	key2 := ShardKey("test/file.txt")
	if key1 != key2 {
		t.Errorf("ShardKey not deterministic: %v vs %v", key1, key2)
	}
}

func containsID(ids []int32, want int32) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

func TestMetadataRing_SplitPlanAndLifecycle(t *testing.T) {
	ring := NewRing([]int32{1, 2, 3, 4, 5}, 3)
	plan, err := ring.BeginSplit(true, 0)
	if err != nil || !plan.DryRun || plan.NewShards != MetadataShards*2 || ring.Migrating() {
		t.Fatalf("dry-run plan=%+v err=%v migrating=%v", plan, err, ring.Migrating())
	}
	plan, err = ring.BeginSplit(false, 0)
	if err != nil || !plan.Migrating || plan.NewShards != plan.OldShards*2 || !ring.Migrating() {
		t.Fatalf("begin plan=%+v err=%v", plan, err)
	}
	if _, err := ring.BeginSplit(false, 0); err == nil {
		t.Fatal("concurrent begin should fail")
	}
	if err := ring.CompleteSplit(); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if ring.Migrating() || len(ring.shards) != plan.NewShards || len(ring.Replicas("hot-key", 3)) != 3 {
		t.Fatalf("bad post-split state migrating=%v shards=%d", ring.Migrating(), len(ring.shards))
	}
}

func TestMetadataRing_MigrationUnionIncludesOldAndNew(t *testing.T) {
	ring := NewRing([]int32{1, 2, 3, 4, 5}, 3)
	oldReplicas := ring.Replicas("hot-key", 3)
	if _, err := ring.BeginSplit(false, 0); err != nil {
		t.Fatalf("begin: %v", err)
	}
	union := ring.MigrationReplicas("hot-key", 3)
	if len(union) < len(oldReplicas) || len(union) > 6 {
		t.Fatalf("migration union=%v old=%v", union, oldReplicas)
	}
	for _, id := range oldReplicas {
		if !containsID(union, id) {
			t.Fatalf("old replica %d missing from union %v", id, union)
		}
	}
	newReplicas := ring.Replicas("hot-key", 3)
	for _, id := range newReplicas {
		if !containsID(union, id) {
			t.Fatalf("new replica %d missing from union %v", id, union)
		}
	}
}

func TestMetadataRing_AbortSplitRestoresOldRing(t *testing.T) {
	ring := NewRing([]int32{1, 2, 3}, 2)
	before := ring.Replicas("k", 2)
	if _, err := ring.BeginSplit(false, 0); err != nil {
		t.Fatalf("begin: %v", err)
	}
	ring.AbortSplit()
	if ring.Migrating() || len(ring.shards) != MetadataShards {
		t.Fatal("abort did not restore old ring")
	}
	got := ring.Replicas("k", 2)
	for i, id := range got {
		if id != before[i] {
			t.Fatalf("abort changed replicas %v -> %v", before, got)
		}
	}
}

func TestMetadataRing_MaybeSplitThresholdAndCap(t *testing.T) {
	ring := NewRing([]int32{1, 2, 3}, 2)
	if _, triggered, err := ring.MaybeSplit(50, SplitPolicy{Threshold: 100}); triggered || err != nil {
		t.Fatalf("below threshold triggered=%v err=%v", triggered, err)
	}
	plan, triggered, err := ring.MaybeSplit(100, SplitPolicy{Threshold: 100, MaxShards: MetadataShards * 2})
	if err != nil || !triggered || plan.NewShards != MetadataShards*2 {
		t.Fatalf("trigger plan=%+v triggered=%v err=%v", plan, triggered, err)
	}
	if _, err := ring.BeginSplit(false, MetadataShards); err == nil {
		t.Fatal("cap must reject growth")
	}
	// Already migrating returns no-op, not error.
	if _, trig, err := ring.MaybeSplit(200, SplitPolicy{Threshold: 1}); err != nil || trig {
		t.Fatalf("migrating maybe split trig=%v err=%v", trig, err)
	}
	ring.AbortSplit()
	if _, err := NewRing(nil, 1).BeginSplit(false, 0); err == nil {
		t.Fatal("empty ring split should fail")
	}
}

func TestMetadataRingVerifyAndAutoComplete(t *testing.T) {
	ring := NewRing([]int32{1, 2, 3}, 2)
	if _, err := ring.CompleteIfVerified(); err == nil {
		t.Fatal("verify without split must fail")
	}
	if _, err := ring.BeginSplit(false, 0); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := ring.VerifySplit(); err != nil {
		t.Fatalf("verify: %v", err)
	}
	done, err := ring.CompleteIfVerified()
	if err != nil || !done || ring.Migrating() {
		t.Fatalf("complete verified done=%v err=%v migrating=%v", done, err, ring.Migrating())
	}
	p := &MetadataRPCProvider{ring: ring}
	if _, err := p.MigrationStatus(); err != nil {
		t.Fatalf("status non-migrating: %v", err)
	}
	if done, err := p.AutoCompleteSplit(); err != nil || done {
		t.Fatalf("auto-complete disabled/non-migrating done=%v err=%v", done, err)
	}
	p.SetSplitPolicy(SplitPolicy{Threshold: 1, AutoComplete: true})
	if _, err := ring.BeginSplit(false, 0); err != nil {
		t.Fatalf("begin2: %v", err)
	}
	if _, err := p.MigrationStatus(); err != nil {
		t.Fatalf("status migrating: %v", err)
	}
	done, err = p.AutoCompleteSplit()
	if err != nil || !done || ring.Migrating() {
		t.Fatalf("auto-complete done=%v err=%v migrating=%v", done, err, ring.Migrating())
	}
}

func TestSplitVerifyInvalidStatesAndTrigger(t *testing.T) {
	bad := &Ring{migrating: true, pendingCount: 4, pendingShards: []int32{1, 2}, nodeIDsSlice: []int32{1}}
	if err := bad.VerifySplit(); err == nil {
		t.Fatal("mismatched pending count should fail")
	}
	noNodes := &Ring{migrating: true, pendingCount: 4, pendingShards: []int32{1, 2, 3, 4}, nodeIDsSlice: nil}
	if err := noNodes.VerifySplit(); err == nil {
		t.Fatal("no nodes should fail")
	}
	ring := NewRing([]int32{1, 2}, 2)
	if _, err := ring.BeginSplit(false, 0); err != nil {
		t.Fatalf("begin: %v", err)
	}
	p := &MetadataRPCProvider{ring: ring}
	if _, err := p.AutoCompleteSplit(); err != nil {
		t.Fatalf("auto disabled: %v", err)
	}
	st, err := p.MigrationStatus()
	if err != nil || !st.Migrating {
		t.Fatalf("status=%+v err=%v", st, err)
	}
	// maybeTriggerSplit with a real CAS store and auto-complete enabled.
	store, serr := storage.NewCASStore(t.TempDir())
	if serr != nil {
		t.Fatalf("store: %v", serr)
	}
	defer func() { _ = store.Close() }()
	if err := store.Put("x", "h1", 1, "", bytes.NewReader([]byte("a"))); err != nil {
		t.Fatalf("put: %v", err)
	}
	p.store = store
	p.SetSplitPolicy(SplitPolicy{Threshold: 1, AutoComplete: true})
	p.maybeTriggerSplit()
	if ring.Migrating() {
		t.Fatal("auto-complete should have committed verified migration")
	}
	// Second trigger logs/ignores without panicking.
	p.maybeTriggerSplit()
}
