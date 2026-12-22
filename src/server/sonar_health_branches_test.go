package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alsotoes/momo/src/storage"
)

type minimalStorageStats struct{}

func (minimalStorageStats) Stats() (int64, int64, error)          { return 0, 0, nil }
func (minimalStorageStats) DataDir() string                       { return "." }
func (minimalStorageStats) GCMetrics() (uint64, uint64)           { return 0, 0 }
func (minimalStorageStats) GetDiskUsage() (uint64, uint64, error) { return 1, 1, nil }
func (minimalStorageStats) ScrubStatus() (bool, int64, uint64)    { return false, 0, 0 }

type branchHealthStorage struct {
	minimalStorageStats
}

func (branchHealthStorage) ScrubStatus() (bool, int64, uint64) { return true, 42, 3 }
func (branchHealthStorage) ActiveLeases() int                  { return 7 }
func (branchHealthStorage) MetadataHintStats() (int64, int64, error) {
	return 0, 0, errors.New("hint stats unavailable")
}
func (branchHealthStorage) RecoveryQoS() *storage.RecoveryQoS { return nil }
func (branchHealthStorage) ReadCacheStats() storage.ReadCacheStats {
	return storage.ReadCacheStats{Enabled: false}
}

func TestDetailedHealthBranchCoverage(t *testing.T) {
	mc := NewMetricsCollector()
	mc.SetClusterStats(&fakeClusterStats{alive: 1, suspect: 1, offline: 2, queries: 1, timeouts: 5})
	mc.SetStorageStats(branchHealthStorage{})
	mc.SetAutoDrainStatus(func() AutoDrainStatus { return AutoDrainStatus{Enabled: false} })
	rec := httptest.NewRecorder()
	mc.detailedHealthHandler(rec, httptest.NewRequest(http.MethodGet, "/health/detailed", nil))
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["state"] != "degraded" || body["peers_alive"] != float64(1) ||
		body["pending_replication_count"] != float64(0) || body["scatter_queries_pending"] != float64(5) {
		t.Fatalf("unexpected health response: %+v", body)
	}
	if body["scrub_status"].(map[string]any)["error_count"] != float64(3) {
		t.Fatalf("scrub status mismatch: %+v", body["scrub_status"])
	}
	if _, ok := body["metadata_hints"]; !ok {
		t.Fatalf("metadata_hints missing: %v", body)
	}
	if _, ok := body["recovery_qos"]; ok {
		t.Fatalf("recovery_qos should be omitted when provider returns nil")
	}
	if _, ok := body["auto_drain"]; ok {
		t.Fatalf("auto_drain should be omitted when disabled")
	}

}

func TestDetailedHealthMinimalProvidersAndStates(t *testing.T) {
	// Minimal provider lacks ActiveLeases and MetadataHintStats.
	mc2 := NewMetricsCollector()
	mc2.SetStorageStats(minimalStorageStats{})
	if running, _, _ := mc2.healthScrubStatus(); running {
		t.Fatal("expected default scrub status")
	}
	if leases := mc2.healthActiveLeases(); leases != 0 {
		t.Fatalf("expected zero leases, got %d", leases)
	}
	if mh := mc2.healthMetadataHints(); mh != nil {
		t.Fatalf("expected nil metadata hints, got %+v", mh)
	}

	for _, tc := range []struct {
		free    uint64
		pct     float64
		suspect int
		want    string
	}{
		{0, 0, 0, "critical"},
		{10, 50, 0, "healthy"},
		{10, 95, 0, "degraded"},
	} {
		if got := healthState(tc.free, tc.pct, tc.suspect); got != tc.want {
			t.Fatalf("healthState(%d,%v,%d) = %q, want %q", tc.free, tc.pct, tc.suspect, got, tc.want)
		}
	}
}
