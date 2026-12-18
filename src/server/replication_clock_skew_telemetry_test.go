package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

func TestReplicationStateClockSkewTelemetry(t *testing.T) {
	s := NewReplicationState()
	now := time.Unix(1_000_000, 0)

	// Within-skew future timestamp records observed skew but not a refusal.
	within := now.Add(2 * time.Second).UnixNano()
	if _, applied := s.applyAtFrom(common.ReplicationChain, within, now, "peer-a"); !applied {
		t.Fatal("within-skew timestamp must apply")
	}
	tel := s.telemetry()
	if tel.MaxObservedSkew != 2*time.Second {
		t.Fatalf("max observed skew = %v, want 2s", tel.MaxObservedSkew)
	}
	if tel.RefusalCount != 0 {
		t.Fatalf("refusal count = %d, want 0", tel.RefusalCount)
	}

	// Beyond-skew future timestamp is refused, raises max skew, and records source.
	future := now.Add(maxReplicationClockSkew + time.Minute).UnixNano()
	if _, applied := s.applyAtFrom(common.ReplicationSplay, future, now, "127.0.0.1:9000"); applied {
		t.Fatal("beyond-skew timestamp must be refused")
	}
	tel = s.telemetry()
	if tel.MaxObservedSkew != maxReplicationClockSkew+time.Minute {
		t.Fatalf("max observed skew = %v, want %v", tel.MaxObservedSkew, maxReplicationClockSkew+time.Minute)
	}
	if tel.RefusalCount != 1 {
		t.Fatalf("refusal count = %d, want 1", tel.RefusalCount)
	}
	if tel.LastRefusalUnixNano != now.UnixNano() {
		t.Fatalf("last refusal time = %d, want %d", tel.LastRefusalUnixNano, now.UnixNano())
	}
	if tel.LastRefusalSource != "127.0.0.1:9000" {
		t.Fatalf("last refusal source = %q", tel.LastRefusalSource)
	}

	// A second refusal increments and updates last source, never lowers max.
	later := now.Add(time.Minute)
	secondFuture := later.Add(maxReplicationClockSkew + time.Minute).UnixNano()
	if _, applied := s.applyAtFrom(common.ReplicationSplay, secondFuture, later, "127.0.0.1:9001"); applied {
		t.Fatal("beyond-skew timestamp must still be refused")
	}
	tel = s.telemetry()
	if tel.RefusalCount != 2 || tel.LastRefusalUnixNano != later.UnixNano() ||
		tel.LastRefusalSource != "127.0.0.1:9001" || tel.MaxObservedSkew != maxReplicationClockSkew+time.Minute {
		t.Fatalf("second refusal telemetry = %+v", tel)
	}
}

func TestReplicationStateClockSkewStaleDoesNotCount(t *testing.T) {
	s := NewReplicationState()
	now := time.Unix(1_000_000, 0)
	if _, applied := s.applyAtFrom(common.ReplicationChain, now.UnixNano(), now, ""); !applied {
		t.Fatal("setup apply failed")
	}
	// Older timestamp is refused as stale, not as a clock-skew refusal.
	if _, applied := s.applyAtFrom(common.ReplicationSplay, now.Add(-time.Minute).UnixNano(), now.Add(time.Minute), "peer-stale"); applied {
		t.Fatal("stale timestamp must be refused")
	}
	tel := s.telemetry()
	if tel.RefusalCount != 0 {
		t.Fatalf("stale refusal must not increment skew count, got %d", tel.RefusalCount)
	}
}

func TestReplicationStateClockSkewSourceSanitizedAndBounded(t *testing.T) {
	s := NewReplicationState()
	now := time.Unix(1_000_000, 0)
	source := "bad\x00source" + strings.Repeat("x", 300)
	future := now.Add(maxReplicationClockSkew + time.Minute).UnixNano()
	if _, applied := s.applyAtFrom(common.ReplicationChain, future, now, source); applied {
		t.Fatal("beyond-skew timestamp must be refused")
	}
	tel := s.telemetry()
	if strings.ContainsRune(tel.LastRefusalSource, 0) {
		t.Fatalf("source not sanitized: %q", tel.LastRefusalSource)
	}
	if len(tel.LastRefusalSource) > 128 {
		t.Fatalf("source length = %d, want <= 128", len(tel.LastRefusalSource))
	}
	if !strings.HasPrefix(tel.LastRefusalSource, "bad_source") {
		t.Fatalf("sanitized source = %q", tel.LastRefusalSource)
	}
}

func TestClockSkewMetricsFromProvider(t *testing.T) {
	mc := NewMetricsCollector()
	mc.SetReplicationStateTelemetry(func() ReplicationStateTelemetry {
		return ReplicationStateTelemetry{
			MaxObservedSkew:     3 * time.Minute,
			RefusalCount:        2,
			LastRefusalUnixNano: 1_700_000_000_000_000_000,
			LastRefusalSource:   "10.0.0.9:5555",
		}
	})
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_replication_clock_skew_seconds 180.000000",
		"momo_replication_clock_skew_refusals_total 2",
		"momo_replication_clock_skew_last_refusal_timestamp_seconds 1700000000.000000",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in metrics output", want)
		}
	}
	if strings.Contains(out, "10.0.0.9:5555") {
		t.Fatalf("metrics must not expose source label: %s", out)
	}
}

func TestClockSkewMetricsZeroWithoutProvider(t *testing.T) {
	mc := NewMetricsCollector()
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_replication_clock_skew_seconds 0.000000",
		"momo_replication_clock_skew_refusals_total 0",
		"momo_replication_clock_skew_last_refusal_timestamp_seconds 0.000000",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in no-provider output", want)
		}
	}
}

func TestDetailedHealthIncludesClockSkewTelemetry(t *testing.T) {
	mc := NewMetricsCollector()
	mc.SetReplicationStateTelemetry(func() ReplicationStateTelemetry {
		return ReplicationStateTelemetry{
			MaxObservedSkew:     11 * time.Minute,
			RefusalCount:        1,
			LastRefusalUnixNano: 1_700_000_000_000_000_000,
			LastRefusalSource:   "bad\x00peer",
		}
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health/detailed", nil)
	mc.detailedHealthHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	block, ok := body["replication_clock_skew"].(map[string]any)
	if !ok {
		t.Fatalf("replication_clock_skew missing: %s", rec.Body.String())
	}
	if block["max_observed_skew_seconds"] != float64(660) ||
		block["refusal_count"] != float64(1) ||
		block["last_refusal_unix_nano"] != float64(1_700_000_000_000_000_000) {
		t.Fatalf("unexpected block: %+v", block)
	}
	src, _ := block["last_refusal_source"].(string)
	if strings.ContainsRune(src, 0) {
		t.Fatalf("health source not sanitized: %q", src)
	}
}

func TestDetailedHealthOmitsClockSkewWithoutProvider(t *testing.T) {
	mc := NewMetricsCollector()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health/detailed", nil)
	mc.detailedHealthHandler(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, present := body["replication_clock_skew"]; present {
		t.Fatalf("block must be omitted without provider: %s", rec.Body.String())
	}
}
