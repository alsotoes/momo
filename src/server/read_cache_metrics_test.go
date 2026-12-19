package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alsotoes/momo/src/storage"
)

type fakeCacheStatsProvider struct {
	st storage.ReadCacheStats
}

func (f fakeCacheStatsProvider) Stats() (int64, int64, error)           { return 0, 0, nil }
func (f fakeCacheStatsProvider) DataDir() string                        { return "" }
func (f fakeCacheStatsProvider) GCMetrics() (uint64, uint64)            { return 0, 0 }
func (f fakeCacheStatsProvider) GetDiskUsage() (uint64, uint64, error)  { return 0, 0, nil }
func (f fakeCacheStatsProvider) ScrubStatus() (bool, int64, uint64)     { return false, 0, 0 }
func (f fakeCacheStatsProvider) ReadCacheStats() storage.ReadCacheStats { return f.st }

func TestReadCacheMetricsAndHealth(t *testing.T) {
	mc := NewMetricsCollector()
	mc.SetStorageStats(fakeCacheStatsProvider{st: storage.ReadCacheStats{
		Enabled: true, Entries: 2, Bytes: 10, MaxBytes: 64, TTLSeconds: 60,
		Hits: 5, Misses: 3, Evictions: 1, Expirations: 1,
	}})
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_read_cache_hits_total 5",
		"momo_read_cache_misses_total 3",
		"momo_read_cache_evictions_total 1",
		"momo_read_cache_entries 2",
		"momo_read_cache_bytes 10",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	rec := httptest.NewRecorder()
	mc.detailedHealthHandler(rec, httptest.NewRequest(http.MethodGet, "/health/detailed", nil))
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	block, ok := body["read_cache"].(map[string]any)
	if !ok || block["hits"] != float64(5) || block["entries"] != float64(2) {
		t.Fatalf("unexpected block: %v", body["read_cache"])
	}
}

func TestReadCacheMetricsZeroAndOmitDisabled(t *testing.T) {
	mc := NewMetricsCollector()
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_read_cache_hits_total 0",
		"momo_read_cache_misses_total 0",
		"momo_read_cache_evictions_total 0",
		"momo_read_cache_entries 0",
		"momo_read_cache_bytes 0",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	mc.SetStorageStats(fakeCacheStatsProvider{st: storage.ReadCacheStats{Enabled: false}})
	rec := httptest.NewRecorder()
	mc.detailedHealthHandler(rec, httptest.NewRequest(http.MethodGet, "/health/detailed", nil))
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, present := body["read_cache"]; present {
		t.Fatal("read_cache must be omitted when disabled")
	}
}
