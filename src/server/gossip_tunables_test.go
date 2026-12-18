package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/p2p"
	"go.uber.org/goleak"
)

func sampleGossipTunables() p2p.GossipTunables {
	return p2p.GossipTunables{
		HeartbeatInterval: time.Second,
		SuspicionTimeout:  5 * time.Second,
		Fanout:            3,
		PingTimeout:       500 * time.Millisecond,
		IndirectPingCount: 3,
		Version:           2,
		Source:            "admin",
	}
}

func TestGossipTunablesMetricsFromProvider(t *testing.T) {
	mc := NewMetricsCollector()
	snap := sampleGossipTunables()
	mc.SetGossipTunables(func() p2p.GossipTunables { return snap })
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_gossip_heartbeat_interval_seconds 1.000000",
		"momo_gossip_suspicion_timeout_seconds 5.000000",
		"momo_gossip_ping_timeout_seconds 0.500000",
		"momo_gossip_fanout 3",
		"momo_gossip_indirect_ping_count 3",
		"momo_gossip_tunables_version 2",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in metrics output", want)
		}
	}
}

func TestGossipTunablesMetricsZeroWithoutProvider(t *testing.T) {
	mc := NewMetricsCollector()
	out := captureMetricsOutput(mc)
	for _, want := range []string{
		"momo_gossip_heartbeat_interval_seconds 0.000000",
		"momo_gossip_suspicion_timeout_seconds 0.000000",
		"momo_gossip_ping_timeout_seconds 0.000000",
		"momo_gossip_fanout 0",
		"momo_gossip_indirect_ping_count 0",
		"momo_gossip_tunables_version 0",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in no-provider output", want)
		}
	}
}

func TestDetailedHealthIncludesGossipTunables(t *testing.T) {
	mc := NewMetricsCollector()
	snap := sampleGossipTunables()
	mc.SetGossipTunables(func() p2p.GossipTunables { return snap })
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health/detailed", nil)
	mc.detailedHealthHandler(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	block, ok := body["gossip_tunables"].(map[string]any)
	if !ok {
		t.Fatalf("gossip_tunables missing: %s", rec.Body.String())
	}
	if block["heartbeat_interval_ms"] != float64(1000) || block["suspicion_timeout_ms"] != float64(5000) ||
		block["ping_timeout_ms"] != float64(500) || block["fanout"] != float64(3) ||
		block["indirect_ping_count"] != float64(3) || block["version"] != float64(2) ||
		block["source"] != "admin" {
		t.Fatalf("unexpected block: %+v", block)
	}
}

func TestDetailedHealthOmitsGossipTunablesWithoutProvider(t *testing.T) {
	mc := NewMetricsCollector()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health/detailed", nil)
	mc.detailedHealthHandler(rec, req)
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if _, present := body["gossip_tunables"]; present {
		t.Fatalf("gossip_tunables must be omitted without provider: %s", rec.Body.String())
	}
}

func TestApplyTunablesPatchJSON(t *testing.T) {
	g := p2p.NewGossiper(p2p.DefaultGossipConfig(1), nil)
	rt := &daemonRuntime{gossip: g}
	if err := rt.applyTunablesPatch([]byte(`{"heartbeat_interval_ms":250,"fanout":0}`)); err != nil {
		t.Fatalf("valid patch: %v", err)
	}
	tun := g.Tunables()
	if tun.HeartbeatInterval != 250*time.Millisecond || tun.Fanout != 0 || tun.Version != 2 || tun.Source != "admin" {
		t.Fatalf("tunables after patch = %+v", tun)
	}
	for _, body := range [][]byte{
		[]byte(""),
		[]byte(`{"unknown_field":1}`),
		[]byte(`{"heartbeat_interval_ms":250} trailing`),
		[]byte(`{"heartbeat_interval_ms":1}`),
		[]byte(`not json`),
	} {
		if err := rt.applyTunablesPatch(body); !errors.Is(err, syscall.EINVAL) {
			t.Fatalf("body %q: expected EINVAL, got %v", body, err)
		}
	}
	if g.Tunables().Version != 2 {
		t.Fatalf("invalid patches changed version: %d", g.Tunables().Version)
	}
}

func TestReloadTunablesEndpoint(t *testing.T) {
	defer goleak.VerifyNone(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mc := NewMetricsCollector()
	var got []byte
	mc.SetReloadTunables(func(body []byte) error {
		got = append([]byte(nil), body...)
		return nil
	})
	port := freePort(t)
	done := make(chan struct{})
	go func() { StartMetricsServer(ctx, "127.0.0.1", port, mc, nil, ""); close(done) }()
	httpGetPort(t, port, "/health")
	base := "http://127.0.0.1:" + strconv.Itoa(port) + "/reload-tunables"

	resp, err := http.Get(base)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", resp.StatusCode)
	}

	payload := `{"heartbeat_interval_ms":250}`
	resp, err = http.Post(base, "application/json", strings.NewReader(payload))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Tunables reloaded") {
		t.Fatalf("POST status=%d body=%q", resp.StatusCode, body)
	}
	if string(got) != payload {
		t.Fatalf("callback body = %q, want %q", got, payload)
	}

	// Oversized body is rejected before the callback.
	big := `{"note":"` + strings.Repeat("x", 5000) + `"}`
	resp, err = http.Post(base, "application/json", strings.NewReader(big))
	if err != nil {
		t.Fatalf("POST big: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("big POST status = %d, want 400", resp.StatusCode)
	}

	cancel()
	<-done
}

func TestReloadTunablesEndpointErrorsAndDisabled(t *testing.T) {
	defer goleak.VerifyNone(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Disabled (no callback) -> 404.
	mcDisabled := NewMetricsCollector()
	port := freePort(t)
	done := make(chan struct{})
	go func() { StartMetricsServer(ctx, "127.0.0.1", port, mcDisabled, nil, ""); close(done) }()
	httpGetPort(t, port, "/health")
	resp, err := http.Post("http://127.0.0.1:"+strconv.Itoa(port)+"/reload-tunables", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatalf("POST disabled: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("disabled status = %d, want 404", resp.StatusCode)
	}
	cancel()
	<-done

	// Invalid callback -> 400; unexpected -> 500.
	for _, tc := range []struct {
		name string
		err  error
		want int
	}{
		{"invalid", fmt.Errorf("bad patch: %w", syscall.EINVAL), http.StatusBadRequest},
		{"internal", errors.New("boom"), http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx2, cancel2 := context.WithCancel(context.Background())
			defer cancel2()
			mc := NewMetricsCollector()
			mc.SetReloadTunables(func([]byte) error { return tc.err })
			p := freePort(t)
			d := make(chan struct{})
			go func() { StartMetricsServer(ctx2, "127.0.0.1", p, mc, nil, ""); close(d) }()
			httpGetPort(t, p, "/health")
			u := &url.URL{Scheme: "http", Host: "127.0.0.1:" + strconv.Itoa(p), Path: "/reload-tunables"}
			r, e := http.Post(u.String(), "application/json", strings.NewReader(`{}`))
			if e != nil {
				t.Fatalf("POST: %v", e)
			}
			_ = r.Body.Close()
			if r.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", r.StatusCode, tc.want)
			}
			cancel2()
			<-d
		})
	}
}
