package storage

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestAccessHeatDisabledNoOp(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	s.RecordAccess("abc")
	if s.AccessHeatEnabled() {
		t.Fatal("heat must be disabled by default")
	}
	if got := s.AccessHeat("abc"); got != 0 {
		t.Fatalf("disabled heat = %d, want 0", got)
	}
	st := s.AccessHeatStats()
	if st.Enabled || st.BucketCapacity != AccessHeatBuckets || st.BucketsUsed != 0 {
		t.Fatalf("disabled stats = %+v", st)
	}
}

func TestAccessHeatRecordDecayClearAndStats(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	s.EnableAccessHeat()
	if !s.AccessHeatEnabled() {
		t.Fatal("heat should be enabled")
	}
	s.RecordAccess("hash-a")
	s.RecordAccess("hash-a")
	s.RecordAccess("hash-b")
	if got := s.AccessHeat("hash-a"); got != 2 {
		t.Fatalf("heat hash-a = %d, want 2", got)
	}
	st := s.AccessHeatStats()
	if !st.Enabled || st.TotalObservations != 3 || st.BucketsUsed == 0 || st.BucketsUsed > 3 {
		t.Fatalf("stats = %+v", st)
	}
	s.DecayAccessHeat()
	if got := s.AccessHeat("hash-a"); got != 1 {
		t.Fatalf("decayed heat hash-a = %d, want 1", got)
	}
	s.ClearAccessHeat("hash-a")
	if got := s.AccessHeat("hash-a"); got != 0 {
		t.Fatalf("cleared heat = %d, want 0", got)
	}
}

func TestAccessHeatIntegratesWithGetAndDrop(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	payload := []byte("access-heat-payload")
	hash := "hash-access-heat"
	if err := s.Put("obj", hash, int64(len(payload)), "", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	s.EnableAccessHeat()
	rc, _, err := s.Get("obj")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	_ = rc.Close()
	if got := s.AccessHeat(hash); got != 1 {
		t.Fatalf("heat after read = %d, want 1", got)
	}
	if err := s.DropBlob(hash); err != nil {
		t.Fatalf("DropBlob: %v", err)
	}
	if got := s.AccessHeat(hash); got != 0 {
		t.Fatalf("heat after drop = %d, want 0", got)
	}
	st := s.AccessHeatStats()
	if st.EvictionsHot != 1 || st.EvictionsFallback != 0 {
		t.Fatalf("eviction stats = %+v", st)
	}
}

func TestAccessHeatBucketBoundsAndCollisions(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	s.EnableAccessHeat()
	for i := 0; i < AccessHeatBuckets*4; i++ {
		s.RecordAccess(fmt.Sprintf("hash-%d", i))
	}
	st := s.AccessHeatStats()
	if st.BucketsUsed > AccessHeatBuckets || st.BucketCapacity != AccessHeatBuckets {
		t.Fatalf("bucket bound exceeded: %+v", st)
	}
	if st.TotalObservations != uint64(AccessHeatBuckets*4) {
		t.Fatalf("observations = %d, want %d", st.TotalObservations, AccessHeatBuckets*4)
	}
	// Colliding hashes share a bucket without allocation growth.
	if s.AccessHeat(strings.Repeat("z", 100)) == 0 {
		// Recording another hash with identical prefix ensures occupancy.
		s.RecordAccess(strings.Repeat("z", 100))
		if s.AccessHeat(strings.Repeat("z", 100)) == 0 {
			t.Fatal("expected occupied bucket")
		}
	}
}

func BenchmarkAccessHeatRecord(b *testing.B) {
	s, err := NewCASStore(b.TempDir())
	if err != nil {
		b.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	s.EnableAccessHeat()
	hash := commonHashForBench()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.RecordAccess(hash)
	}
}

func commonHashForBench() string {
	return strings.Repeat("a", 64)
}
