package storage

import (
	"sync/atomic"
)

// AccessHeatBuckets is the fixed size of the in-memory access-heat sketch
// (#1442). 4096 atomic counters (~32 KiB) bound memory and the hot path stays
// lock-free and allocation-free. Collisions are intentionally approximate: the
// sketch is a placement hint for cold-data shedding, never a durability input.
const AccessHeatBuckets = 4096

// AccessHeatStats is a bounded telemetry snapshot for health and metrics.
type AccessHeatStats struct {
	Enabled           bool
	BucketCapacity    int
	BucketsUsed       int
	TotalObservations uint64
	EvictionsHot      uint64
	EvictionsFallback uint64
}

type accessHeatTable struct {
	counters          [AccessHeatBuckets]atomic.Uint64
	evictionsHot      atomic.Uint64
	evictionsFallback atomic.Uint64
}

// accessHeatIndex maps a blob hash to a bounded bucket without allocating.
func accessHeatIndex(hash string) uint32 {
	var h uint32 = 2166136261
	for i := 0; i < len(hash); i++ {
		h ^= uint32(hash[i])
		h *= 16777619
	}
	return h & (AccessHeatBuckets - 1)
}

// EnableAccessHeat arms the bounded access-heat sketch. Idempotent; when it is
// never called the read path pays only a nil pointer load and behavior is
// unchanged (#1442).
func (s *CASStore) EnableAccessHeat() {
	if s.heat.Load() == nil {
		s.heat.CompareAndSwap(nil, &accessHeatTable{})
	}
}

// AccessHeatEnabled reports whether the sketch is armed.
func (s *CASStore) AccessHeatEnabled() bool { return s.heat.Load() != nil }

// RecordAccess records one read of hash in the bounded sketch. Lock-free and
// allocation-free; no-op when heat tracking is disabled.
func (s *CASStore) RecordAccess(hash string) {
	t := s.heat.Load()
	if t == nil || hash == "" {
		return
	}
	t.counters[accessHeatIndex(hash)].Add(1)
}

// AccessHeat returns the observed access bucket count for hash (0 when heat
// tracking is disabled or the bucket has no observed reads).
func (s *CASStore) AccessHeat(hash string) uint64 {
	t := s.heat.Load()
	if t == nil || hash == "" {
		return 0
	}
	return t.counters[accessHeatIndex(hash)].Load()
}

// DecayAccessHeat halves every bucket so old access history fades; called once
// per rebalance evaluation when heat is enabled. Approximate under concurrent
// reads by design (hint only).
func (s *CASStore) DecayAccessHeat() {
	t := s.heat.Load()
	if t == nil {
		return
	}
	for i := range t.counters {
		if v := t.counters[i].Load(); v > 0 {
			t.counters[i].Store(v / 2)
		}
	}
}

// ClearAccessHeat resets the bucket for a dropped/GC-deleted blob.
func (s *CASStore) ClearAccessHeat(hash string) {
	t := s.heat.Load()
	if t == nil || hash == "" {
		return
	}
	t.counters[accessHeatIndex(hash)].Store(0)
}

// RecordHeatEviction counts one shed blob as hot (observed reads) or fallback
// (no observed heat) for telemetry.
func (s *CASStore) RecordHeatEviction(hash string) {
	t := s.heat.Load()
	if t == nil {
		return
	}
	if s.AccessHeat(hash) > 0 {
		t.evictionsHot.Add(1)
	} else {
		t.evictionsFallback.Add(1)
	}
}

// AccessHeatStats returns a bounded snapshot for telemetry.
func (s *CASStore) AccessHeatStats() AccessHeatStats {
	t := s.heat.Load()
	stats := AccessHeatStats{BucketCapacity: AccessHeatBuckets}
	if t == nil {
		return stats
	}
	stats.Enabled = true
	for i := range t.counters {
		v := t.counters[i].Load()
		if v > 0 {
			stats.BucketsUsed++
			stats.TotalObservations += v
		}
	}
	stats.EvictionsHot = t.evictionsHot.Load()
	stats.EvictionsFallback = t.evictionsFallback.Load()
	return stats
}
