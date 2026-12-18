package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func sampleConnectionCapacityInfo() ConnectionCapacityInfo {
	return ConnectionCapacityInfo{
		Model:                    "derived",
		Capacity:                 1024,
		CurrentLimit:             512,
		Active:                   3,
		EstimatedPerConnRAMBytes: derivedPerConnRAMBytes(),
		UsableRAMBytes:           8 << 30,
		FDCeiling:                1024,
		RAMCeiling:               4915,
		MinClamp:                 MinConcurrentConnections,
		MaxClamp:                 MaxConcurrentConnections,
		BindingConstraint:        "fd",
		ReplicationLimit:         1000,
	}
}

func TestConnectionCapacityMetricsFromProvider(t *testing.T) {
	mc := NewMetricsCollector()
	snap := sampleConnectionCapacityInfo()
	mc.SetConnectionCapacity(func() ConnectionCapacityInfo { return snap })
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_connection_capacity 1024",
		"momo_connection_current_limit 512",
		"momo_connection_active 3",
		"momo_connection_estimated_ram_bytes 1703936",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in metrics output", want)
		}
	}
}

func TestConnectionCapacityMetricsZeroWithoutProvider(t *testing.T) {
	mc := NewMetricsCollector()
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_connection_capacity 0",
		"momo_connection_current_limit 0",
		"momo_connection_active 0",
		"momo_connection_estimated_ram_bytes 0",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in no-provider output", want)
		}
	}
}

func TestDetailedHealthIncludesConnectionCapacity(t *testing.T) {
	mc := NewMetricsCollector()
	snap := sampleConnectionCapacityInfo()
	mc.SetConnectionCapacity(func() ConnectionCapacityInfo { return snap })
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health/detailed", nil)
	mc.detailedHealthHandler(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	block, ok := body["connection_capacity"].(map[string]any)
	if !ok {
		t.Fatalf("connection_capacity missing: %s", rec.Body.String())
	}
	if block["capacity"] != float64(1024) || block["current_limit"] != float64(512) ||
		block["active"] != float64(3) || block["binding_constraint"] != "fd" ||
		block["model"] != "derived" || block["replication_limit"] != float64(1000) {
		t.Fatalf("unexpected block: %+v", block)
	}
}

func TestDetailedHealthOmitsConnectionCapacityWithoutProvider(t *testing.T) {
	mc := NewMetricsCollector()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health/detailed", nil)
	mc.detailedHealthHandler(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, present := body["connection_capacity"]; present {
		t.Fatalf("connection_capacity must be omitted without provider: %s", rec.Body.String())
	}
}
