package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alsotoes/momo/src/storage"
)

type fakeQoSStatsProvider struct {
	fakeCacheStatsProvider
	q *storage.RecoveryQoS
}

func (f fakeQoSStatsProvider) RecoveryQoS() *storage.RecoveryQoS { return f.q }

func TestRecoveryQoSMetricsAndHealth(t *testing.T) {
	mc := NewMetricsCollector()
	mc.SetStorageStats(fakeQoSStatsProvider{q: &storage.RecoveryQoS{}})
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_recovery_qos_paused 0",
		"momo_recovery_qos_throttled_total 0",
		"momo_recovery_qos_waits_total 0",
		"momo_recovery_qos_active 0",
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
	if _, ok := body["recovery_qos"].(map[string]any); !ok {
		t.Fatalf("recovery_qos missing: %s", rec.Body.String())
	}
	// Without provider the health block is omitted.
	mc2 := NewMetricsCollector()
	rec2 := httptest.NewRecorder()
	mc2.detailedHealthHandler(rec2, httptest.NewRequest(http.MethodGet, "/health/detailed", nil))
	var body2 map[string]any
	_ = json.Unmarshal(rec2.Body.Bytes(), &body2)
	if _, present := body2["recovery_qos"]; present {
		t.Fatal("recovery_qos must be omitted without provider")
	}
}

type fakeRawSpaceProvider struct {
	fakeQoSStatsProvider
	used, free, frag, cap int64
	ok                    bool
}

func (f fakeRawSpaceProvider) RawSpaceStats() (int64, int64, int64, int64, bool) {
	return f.used, f.free, f.frag, f.cap, f.ok
}

func TestRawSpaceMetrics(t *testing.T) {
	mc := NewMetricsCollector()
	mc.SetStorageStats(fakeRawSpaceProvider{fakeQoSStatsProvider: fakeQoSStatsProvider{}, used: 10, free: 5, frag: 5, cap: 20, ok: true})
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_raw_used_bytes 10", "momo_raw_free_bytes 5",
		"momo_raw_fragmented_bytes 5", "momo_raw_capacity_bytes 20",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	mc2 := NewMetricsCollector()
	mc2.SetStorageStats(fakeRawSpaceProvider{fakeQoSStatsProvider: fakeQoSStatsProvider{}, ok: false})
	if strings.Contains(captureMetricsOutput(mc2), "momo_raw_used_bytes") {
		t.Fatal("raw metrics emitted when inactive")
	}
}

func TestPlacementMetricsAndHealth(t *testing.T) {
	mc := NewMetricsCollector()
	fp := "abc123"
	mc.SetPlacementStatus(fp, true)
	out := captureMetricsOutput(mc)
	for _, want := range []string{"momo_placement_fingerprint_info", "momo_placement_fingerprint_mismatch 1"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	rec := httptest.NewRecorder()
	mc.detailedHealthHandler(rec, httptest.NewRequest(http.MethodGet, "/health/detailed", nil))
	if !strings.Contains(rec.Body.String(), `"placement"`) || !strings.Contains(rec.Body.String(), `"mismatch":true`) {
		t.Fatalf("health missing placement: %s", rec.Body.String())
	}
}
