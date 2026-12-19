package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoadRedirectMetricsAndHealth(t *testing.T) {
	mc := NewMetricsCollector()
	st := LoadRedirectStatus{Enabled: true, Attempts: 5, Successes: 3, Fallbacks: 1, Rejections: 2, Cohesion: 1, CooldownSeconds: 5, CohesionRatio: 2, CohesionMinPeers: 2}
	mc.SetLoadRedirectStatus(func() LoadRedirectStatus { return st })
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_load_redirect_attempts_total 5",
		"momo_load_redirect_successes_total 3",
		"momo_load_redirect_fallbacks_total 1",
		"momo_load_redirect_rejections_total 2",
		"momo_load_redirect_cohesion_total 1",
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
	block, ok := body["load_redirect"].(map[string]any)
	if !ok {
		t.Fatalf("load_redirect missing: %s", rec.Body.String())
	}
	if block["attempts"] != float64(5) || block["successes"] != float64(3) || block["cohesion"] != float64(1) {
		t.Fatalf("unexpected block: %+v", block)
	}
}

func TestLoadRedirectMetricsZeroWithoutProvider(t *testing.T) {
	mc := NewMetricsCollector()
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_load_redirect_attempts_total 0",
		"momo_load_redirect_successes_total 0",
		"momo_load_redirect_fallbacks_total 0",
		"momo_load_redirect_rejections_total 0",
		"momo_load_redirect_cohesion_total 0",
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
	if _, present := body["load_redirect"]; present {
		t.Fatal("load_redirect must be omitted without provider")
	}
}
