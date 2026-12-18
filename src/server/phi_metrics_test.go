package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alsotoes/momo/src/p2p"
)

func samplePhiStatus() p2p.PhiStatus {
	return p2p.PhiStatus{
		Mode:       p2p.PhiModeEnforce,
		WindowSize: 100,
		MinSamples: 8,
		Threshold:  8,
		Scores:     map[int32]float64{2: 1.25, 3: 9.5},
		Crossings:  2,
		Suspicions: 1,
	}
}

func TestPhiMetricsFromProvider(t *testing.T) {
	mc := NewMetricsCollector()
	st := samplePhiStatus()
	mc.SetPhiStatus(func() p2p.PhiStatus { return st })
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_phi_enabled 1",
		"momo_phi_score{peer=\"2\"} 1.250",
		"momo_phi_score{peer=\"3\"} 9.500",
		"momo_phi_threshold_crossings_total 2",
		"momo_phi_suspicions_total 1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in metrics output", want)
		}
	}
}

func TestPhiMetricsZeroWithoutProvider(t *testing.T) {
	mc := NewMetricsCollector()
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_phi_enabled 0",
		"momo_phi_threshold_crossings_total 0",
		"momo_phi_suspicions_total 0",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in no-provider output", want)
		}
	}
	if strings.Contains(out, `momo_phi_score{peer=`) {
		t.Fatalf("no peer score expected without provider: %s", out)
	}
}

func TestDetailedHealthIncludesPhiFailureDetector(t *testing.T) {
	mc := NewMetricsCollector()
	st := samplePhiStatus()
	mc.SetPhiStatus(func() p2p.PhiStatus { return st })
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health/detailed", nil)
	mc.detailedHealthHandler(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	block, ok := body["phi_failure_detector"].(map[string]any)
	if !ok {
		t.Fatalf("phi_failure_detector missing: %s", rec.Body.String())
	}
	scores, ok := block["scores"].(map[string]any)
	if !ok || scores["2"] != 1.25 || scores["3"] != 9.5 {
		t.Fatalf("unexpected scores: %+v", block["scores"])
	}
	if block["mode"] != "enforce" || block["window_size"] != float64(100) ||
		block["min_samples"] != float64(8) || block["threshold"] != float64(8) ||
		block["threshold_crossings"] != float64(2) || block["suspicions"] != float64(1) {
		t.Fatalf("unexpected block: %+v", block)
	}
}

func TestDetailedHealthOmitsPhiWithoutProvider(t *testing.T) {
	mc := NewMetricsCollector()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health/detailed", nil)
	mc.detailedHealthHandler(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, present := body["phi_failure_detector"]; present {
		t.Fatalf("phi_failure_detector must be omitted without provider: %s", rec.Body.String())
	}
}
