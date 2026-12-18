package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alsotoes/momo/src/storage"
)

type heatStatsStorage struct {
	*fakeStorageStats
	st storage.AccessHeatStats
}

func (h *heatStatsStorage) AccessHeatStats() storage.AccessHeatStats { return h.st }

func sampleAccessHeatStats() storage.AccessHeatStats {
	return storage.AccessHeatStats{
		Enabled:           true,
		BucketCapacity:    storage.AccessHeatBuckets,
		BucketsUsed:       12,
		TotalObservations: 42,
		EvictionsHot:      2,
		EvictionsFallback: 7,
	}
}

func TestAccessHeatMetricsFromProvider(t *testing.T) {
	mc := NewMetricsCollector()
	mc.SetStorageStats(&heatStatsStorage{fakeStorageStats: &fakeStorageStats{dir: "."}, st: sampleAccessHeatStats()})
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_access_heat_enabled 1",
		"momo_access_heat_buckets_used 12",
		"momo_access_heat_observations_total 42",
		"momo_access_heat_evictions_hot_total 2",
		"momo_access_heat_evictions_fallback_total 7",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in metrics output", want)
		}
	}
}

func TestAccessHeatMetricsZeroWithoutProvider(t *testing.T) {
	mc := NewMetricsCollector()
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_access_heat_enabled 0",
		"momo_access_heat_buckets_used 0",
		"momo_access_heat_observations_total 0",
		"momo_access_heat_evictions_hot_total 0",
		"momo_access_heat_evictions_fallback_total 0",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in no-provider output", want)
		}
	}
}

func TestDetailedHealthIncludesAccessHeat(t *testing.T) {
	mc := NewMetricsCollector()
	mc.SetStorageStats(&heatStatsStorage{fakeStorageStats: &fakeStorageStats{dir: "."}, st: sampleAccessHeatStats()})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health/detailed", nil)
	mc.detailedHealthHandler(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	block, ok := body["access_heat"].(map[string]any)
	if !ok {
		t.Fatalf("access_heat missing: %s", rec.Body.String())
	}
	if block["enabled"] != true || block["bucket_capacity"] != float64(storage.AccessHeatBuckets) ||
		block["buckets_used"] != float64(12) || block["total_observations"] != float64(42) ||
		block["evictions_hot"] != float64(2) || block["evictions_fallback"] != float64(7) {
		t.Fatalf("unexpected block: %+v", block)
	}
}

func TestDetailedHealthOmitsAccessHeatWithoutStats(t *testing.T) {
	mc := NewMetricsCollector()
	mc.SetStorageStats(plainStorageStats{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health/detailed", nil)
	mc.detailedHealthHandler(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, present := body["access_heat"]; present {
		t.Fatalf("access_heat must be omitted without stats: %s", rec.Body.String())
	}
}
