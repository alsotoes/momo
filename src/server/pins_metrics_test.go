package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// pinStatsStorage is a fake storage provider exposing PinStats (#1577).
type pinStatsStorage struct {
	*fakeStorageStats
	active int
	err    error
}

func (p *pinStatsStorage) PinStats() (int, error) { return p.active, p.err }

func TestPinMetricsFromProvider(t *testing.T) {
	mc := NewMetricsCollector()
	mc.SetStorageStats(&pinStatsStorage{fakeStorageStats: &fakeStorageStats{dir: "."}, active: 3})
	out := captureMetricsOutput(mc)
	if !strings.Contains(out, "momo_pins_active 3") {
		t.Fatalf("missing momo_pins_active 3 in output")
	}
}

func TestPinMetricsZeroWithoutProvider(t *testing.T) {
	mc := NewMetricsCollector()
	out := captureMetricsOutput(mc)
	if !strings.Contains(out, "momo_pins_active 0") {
		t.Fatalf("missing momo_pins_active 0 without provider")
	}
}

func TestDetailedHealthPinsBlock(t *testing.T) {
	mc := NewMetricsCollector()
	mc.SetStorageStats(&pinStatsStorage{fakeStorageStats: &fakeStorageStats{dir: "."}, active: 7})
	rec := httptest.NewRecorder()
	mc.detailedHealthHandler(rec, httptest.NewRequest(http.MethodGet, "/health/detailed", nil))
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	block, ok := body["pins"].(map[string]any)
	if !ok || block["active"] != float64(7) {
		t.Fatalf("unexpected pins block: %v", body["pins"])
	}

	// Provider reporting an error omits the block instead of failing health.
	mc2 := NewMetricsCollector()
	mc2.SetStorageStats(&pinStatsStorage{fakeStorageStats: &fakeStorageStats{dir: "."}, err: errPinMetricsTest})
	rec2 := httptest.NewRecorder()
	mc2.detailedHealthHandler(rec2, httptest.NewRequest(http.MethodGet, "/health/detailed", nil))
	var body2 map[string]any
	if err := json.Unmarshal(rec2.Body.Bytes(), &body2); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, present := body2["pins"]; present {
		t.Fatalf("pins block must be omitted on error: %s", rec2.Body.String())
	}
}

var errPinMetricsTest = &pinMetricsTestError{}

type pinMetricsTestError struct{}

func (*pinMetricsTestError) Error() string { return "pin stats unavailable" }
