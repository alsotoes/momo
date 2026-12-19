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
