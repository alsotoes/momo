package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type hintStatsStorage struct {
	*fakeStorageStats
	pending int64
	oldest  int64
	err     error
}

func (h *hintStatsStorage) MetadataHintStats() (int64, int64, error) {
	return h.pending, h.oldest, h.err
}

type plainStorageStats struct{}

func (plainStorageStats) Stats() (int64, int64, error)          { return 0, 0, nil }
func (plainStorageStats) DataDir() string                       { return "." }
func (plainStorageStats) GCMetrics() (uint64, uint64)           { return 0, 0 }
func (plainStorageStats) GetDiskUsage() (uint64, uint64, error) { return 0, 0, nil }
func (plainStorageStats) ScrubStatus() (bool, int64, uint64)    { return false, 0, 0 }

func TestMetadataHintMetricsFromProvider(t *testing.T) {
	mc := NewMetricsCollector()
	oldest := time.Now().Add(-30 * time.Second).UnixNano()
	mc.SetStorageStats(&hintStatsStorage{
		fakeStorageStats: &fakeStorageStats{dir: "."},
		pending:          2,
		oldest:           oldest,
	})
	out := captureMetricsOutput(mc)
	if !strings.Contains(out, "momo_metadata_hints_pending 2") {
		t.Fatalf("missing pending gauge in: %s", out)
	}
	start := strings.Index(out, "momo_metadata_hint_replay_lag_seconds ")
	if start < 0 {
		t.Fatalf("missing replay lag gauge in: %s", out)
	}
	if strings.Contains(out[start:start+80], " 0.000000\n") {
		t.Fatalf("expected positive replay lag, got: %s", out[start:start+80])
	}
}

func TestMetadataHintMetricsZeroWithoutProvider(t *testing.T) {
	mc := NewMetricsCollector()
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_metadata_hints_pending 0",
		"momo_metadata_hint_replay_lag_seconds 0.000000",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in no-provider output", want)
		}
	}
}

func TestDetailedHealthIncludesMetadataHints(t *testing.T) {
	mc := NewMetricsCollector()
	oldest := time.Now().Add(-10 * time.Second).UnixNano()
	mc.SetStorageStats(&hintStatsStorage{
		fakeStorageStats: &fakeStorageStats{dir: "."},
		pending:          3,
		oldest:           oldest,
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health/detailed", nil)
	mc.detailedHealthHandler(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	block, ok := body["metadata_hints"].(map[string]any)
	if !ok {
		t.Fatalf("metadata_hints missing: %s", rec.Body.String())
	}
	if block["pending"] != float64(3) || block["oldest_unix_nano"] != float64(oldest) {
		t.Fatalf("unexpected block: %+v", block)
	}
	lag, ok := block["replay_lag_seconds"].(float64)
	if !ok || lag <= 0 {
		t.Fatalf("expected positive replay_lag_seconds: %+v", block)
	}
}

func TestDetailedHealthOmitsMetadataHintsWithoutStats(t *testing.T) {
	mc := NewMetricsCollector()
	mc.SetStorageStats(plainStorageStats{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health/detailed", nil)
	mc.detailedHealthHandler(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, present := body["metadata_hints"]; present {
		t.Fatalf("metadata_hints must be omitted without stats support: %s", rec.Body.String())
	}
}
