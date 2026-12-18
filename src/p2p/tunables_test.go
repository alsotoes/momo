package p2p

import (
	"errors"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"go.uber.org/goleak"
)

func TestGossipTunablesDefaults(t *testing.T) {
	g := NewGossiper(DefaultGossipConfig(1), nil)
	tun := g.Tunables()
	if tun.HeartbeatInterval != time.Second || tun.SuspicionTimeout != 5*time.Second ||
		tun.Fanout != 3 || tun.PingTimeout != 500*time.Millisecond || tun.IndirectPingCount != 3 {
		t.Fatalf("unexpected defaults: %+v", tun)
	}
	if tun.Version != 1 || tun.Source != "config" {
		t.Fatalf("version/source = %d/%q", tun.Version, tun.Source)
	}
	if err := tun.validate(); err != nil {
		t.Fatalf("defaults must validate: %v", err)
	}
}

func TestGossipTunablesZeroConfigFallsBack(t *testing.T) {
	g := NewGossiper(GossipConfig{LocalID: 1}, nil)
	tun := g.Tunables()
	if tun.HeartbeatInterval <= 0 || tun.SuspicionTimeout <= 0 || tun.PingTimeout <= 0 || tun.IndirectPingCount <= 0 {
		t.Fatalf("zero config must fall back to defaults: %+v", tun)
	}
	if err := tun.validate(); err != nil {
		t.Fatalf("snapshot must be valid: %v", err)
	}
}

func TestApplyTunablesPatchPartialAndNoop(t *testing.T) {
	g := NewGossiper(DefaultGossipConfig(1), nil)
	hb := int64(250)
	ping := int64(100)
	if err := g.ApplyTunablesPatch(GossipTunablesPatch{HeartbeatIntervalMs: &hb, PingTimeoutMs: &ping}, "admin"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	tun := g.Tunables()
	if tun.HeartbeatInterval != 250*time.Millisecond || tun.PingTimeout != 100*time.Millisecond {
		t.Fatalf("patched intervals = %v/%v", tun.HeartbeatInterval, tun.PingTimeout)
	}
	if tun.SuspicionTimeout != 5*time.Second || tun.Fanout != 3 || tun.IndirectPingCount != 3 {
		t.Fatalf("unpatched fields changed: %+v", tun)
	}
	if tun.Version != 2 || tun.Source != "admin" {
		t.Fatalf("version/source = %d/%q", tun.Version, tun.Source)
	}
	// Identical patch is a no-op (no version bump).
	if err := g.ApplyTunablesPatch(GossipTunablesPatch{HeartbeatIntervalMs: &hb}, "admin"); err != nil {
		t.Fatalf("noop apply: %v", err)
	}
	if g.Tunables().Version != 2 {
		t.Fatalf("noop bumped version: %d", g.Tunables().Version)
	}
}

func TestApplyTunablesPatchRejectsInvalid(t *testing.T) {
	cases := []struct {
		name  string
		patch GossipTunablesPatch
		field string
	}{
		{"heartbeat low", GossipTunablesPatch{HeartbeatIntervalMs: int64Ptr(1)}, "heartbeat_interval_ms"},
		{"heartbeat high", GossipTunablesPatch{HeartbeatIntervalMs: int64Ptr(60001)}, "heartbeat_interval_ms"},
		{"suspicion zero", GossipTunablesPatch{SuspicionTimeoutMs: int64Ptr(0)}, "suspicion_timeout_ms"},
		{"ping zero", GossipTunablesPatch{PingTimeoutMs: int64Ptr(0)}, "ping_timeout_ms"},
		{"fanout negative", GossipTunablesPatch{Fanout: intPtr(-1)}, "fanout"},
		{"fanout high", GossipTunablesPatch{Fanout: intPtr(11)}, "fanout"},
		{"indirect zero", GossipTunablesPatch{IndirectPingCount: intPtr(0)}, "indirect_ping_count"},
		{"indirect high", GossipTunablesPatch{IndirectPingCount: intPtr(11)}, "indirect_ping_count"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := NewGossiper(DefaultGossipConfig(1), nil)
			err := g.ApplyTunablesPatch(tc.patch, "admin")
			if err == nil || !errors.Is(err, syscall.EINVAL) || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("expected EINVAL naming %s, got %v", tc.field, err)
			}
			tun := g.Tunables()
			if tun.Version != 1 || tun.HeartbeatInterval != time.Second || tun.Fanout != 3 {
				t.Fatalf("invalid patch mutated snapshot: %+v", tun)
			}
		})
	}
}

func tunablesReader(g *Gossiper, stop <-chan struct{}, invalid chan<- error) {
	for {
		select {
		case <-stop:
			return
		default:
		}
		if err := g.Tunables().validate(); err != nil {
			invalid <- err
			return
		}
	}
}

func TestTunablesConcurrentReadersWriters(t *testing.T) {
	defer goleak.VerifyNone(t)
	g := NewGossiper(DefaultGossipConfig(1), nil)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	invalid := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tunablesReader(g, stop, invalid)
		}()
	}
	for i := 0; i < 100; i++ {
		hb := int64(10 + i%40)
		if err := g.ApplyTunablesPatch(GossipTunablesPatch{HeartbeatIntervalMs: &hb}, "test"); err != nil {
			t.Fatalf("apply %d: %v", i, err)
		}
	}
	close(stop)
	wg.Wait()
	select {
	case err := <-invalid:
		t.Fatalf("observed invalid snapshot: %v", err)
	default:
	}
	if g.Tunables().Version != 101 {
		t.Fatalf("version = %d, want 101", g.Tunables().Version)
	}
}

func TestHeartbeatLoopAppliesPatchedInterval(t *testing.T) {
	cfg := DefaultGossipConfig(1)
	cfg.HeartbeatInterval = time.Hour
	cfg.PingTimeout = 10 * time.Millisecond
	tr := newLoadTransport(2)
	tr.pm.Get(2).SetState(PeerStateAlive)
	g := NewGossiper(cfg, tr)
	g.Start()
	defer func() { _ = g.Close() }()

	if len(tr.sentOfType(MsgHeartbeat)) != 0 {
		t.Fatal("heartbeat sent before cadence elapsed")
	}
	hb := int64(10)
	if err := g.ApplyTunablesPatch(GossipTunablesPatch{HeartbeatIntervalMs: &hb}, "admin"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for len(tr.sentOfType(MsgHeartbeat)) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := len(tr.sentOfType(MsgHeartbeat)); got == 0 {
		t.Fatal("heartbeat cadence change did not apply to the running loop")
	}
}

func TestAdaptiveTimeoutUsesPatchedBase(t *testing.T) {
	g := NewGossiper(DefaultGossipConfig(1), nil)
	susp := int64(250)
	if err := g.ApplyTunablesPatch(GossipTunablesPatch{SuspicionTimeoutMs: &susp}, "admin"); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if got := g.adaptiveTimeout(99); got != 250*time.Millisecond {
		t.Fatalf("unknown peer timeout = %v, want 250ms", got)
	}
	g.rtt.Update(1, 100*time.Millisecond) // 10x RTT = 1s, above base; cap 5x=1.25s
	if got := g.adaptiveTimeout(1); got != time.Second {
		t.Fatalf("rtt timeout = %v, want 1s", got)
	}
}

func int64Ptr(v int64) *int64 { return &v }
func intPtr(v int) *int       { return &v }
