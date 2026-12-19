package server

import (
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/p2p"
)

func redirectTestCmap() *common.ClusterMap {
	return &common.ClusterMap{Nodes: []*common.Node{
		{ID: 0, Weight: 1},
		{ID: 1, Weight: 1, Domain: "b"},
		{ID: 2, Weight: 1, Domain: "c"},
	}}
}

func loadAt(disk uint8, inflight uint32, now time.Time) p2p.PeerLoad {
	return p2p.PeerLoad{DiskUsedPercent: disk, InflightRequests: inflight, UpdatedUnixNano: now.UnixNano()}
}

func newRedirectTestPolicy(local p2p.PeerLoad, peers map[int32]p2p.PeerLoad, alive map[int32]bool, enabled bool) (*loadRedirectPolicy, *MetricsCollector, time.Time) {
	now := time.Now()
	mc := NewMetricsCollector()
	cfg := common.ConfigurationLoadRedirect{
		Enabled:                enabled,
		LocalDiskSaturated:     95,
		LocalInflightSaturated: 1000,
		CooldownSeconds:        5,
		CohesionRatio:          2.0,
		CohesionMinPeers:       2,
	}
	p := newLoadRedirectPolicy(cfg, loadRedirectDeps{
		self: 0, cmap: redirectTestCmap(), rf: 2,
		localLoad: func() p2p.PeerLoad { return local },
		peerLoad:  func(id int32) (p2p.PeerLoad, bool) { l, ok := peers[id]; return l, ok },
		peerAlive: func(id int32) bool { v, ok := alive[id]; return !ok || v },
		metrics:   mc, nodes: 3,
	})
	p.now = func() time.Time { return now }
	return p, mc, now
}

func TestLoadRedirectDisabledRejects(t *testing.T) {
	now := time.Now()
	policy, mc, _ := newRedirectTestPolicy(loadAt(99, 2000, now), map[int32]p2p.PeerLoad{
		1: loadAt(10, 5, now), 2: loadAt(10, 5, now),
	}, map[int32]bool{1: true, 2: true}, false)
	if _, ok := policy.RedirectTarget("hash"); ok {
		t.Fatal("disabled policy must not redirect")
	}
	if st := policy.Status(); st.Enabled || mc.loadRedirectAttempts.Load() != 0 || mc.loadRedirectRejections.Load() != 0 {
		t.Fatalf("disabled sanitized status: %+v", st)
	}
}

func TestLoadRedirectHealthyLocalNoRedirect(t *testing.T) {
	now := time.Now()
	policy, _, _ := newRedirectTestPolicy(loadAt(10, 5, now), map[int32]p2p.PeerLoad{
		1: loadAt(10, 5, now), 2: loadAt(10, 5, now),
	}, nil, true)
	if _, ok := policy.RedirectTarget("hash"); ok {
		t.Fatal("healthy local must serve locally")
	}
}

func TestLoadRedirectSaturatedChoosesHealthyAlivePlacementPeer(t *testing.T) {
	now := time.Now()
	policy, mc, _ := newRedirectTestPolicy(loadAt(99, 2000, now), map[int32]p2p.PeerLoad{
		1: loadAt(20, 10, now),
		2: loadAt(99, 2000, now), // saturated
	}, map[int32]bool{1: true, 2: true}, true)
	peer, ok := policy.RedirectTarget("hash")
	if !ok || peer.ID != 1 {
		t.Fatalf("expected peer 1, got %+v ok=%v", peer, ok)
	}
	if mc.loadRedirectAttempts.Load() != 1 || mc.loadRedirectSuccesses.Load() != 0 {
		t.Fatalf("attempt counter mismatch")
	}
	// Cooldown blocks an immediate second redirect to the same peer.
	if _, ok := policy.RedirectTarget("hash2"); ok {
		t.Fatal("cooldown must block immediate redirect to same peer")
	}
	if mc.loadRedirectRejections.Load() == 0 {
		t.Fatal("cooldown rejection must be counted")
	}
	policy.ReportRedirect(peer, true)
	policy.ReportRedirect(peer, false)
	if mc.loadRedirectSuccesses.Load() != 1 || mc.loadRedirectFallbacks.Load() != 1 {
		t.Fatalf("redirect result counters wrong")
	}
}

func TestLoadRedirectUnknownOrDeadPeerRejected(t *testing.T) {
	now := time.Now()
	policy, mc, _ := newRedirectTestPolicy(loadAt(99, 2000, now), map[int32]p2p.PeerLoad{
		1: loadAt(10, 1, now),
	}, map[int32]bool{1: false, 2: true}, true)
	if _, ok := policy.RedirectTarget("hash"); ok {
		t.Fatal("dead peer must not be redirected to")
	}
	// No fresh reports: reject.
	policy2, _, _ := newRedirectTestPolicy(loadAt(99, 2000, now), map[int32]p2p.PeerLoad{
		1: loadAt(10, 1, now.Add(-2*time.Minute)),
		2: loadAt(10, 1, now),
	}, map[int32]bool{1: true, 2: true}, true)
	if _, ok := policy2.RedirectTarget("hash"); ok {
		t.Fatal("stale report must not be used")
	}
	if mc.loadRedirectRejections.Load() == 0 {
		t.Fatal("rejection must be counted")
	}
}

func TestLoadRedirectCohesionAlignsWithPeerMedian(t *testing.T) {
	now := time.Now()
	// Local not saturated (disk 10, inflight 40), but peers median 5 -> 40 >= 2x5.
	policy, mc, _ := newRedirectTestPolicy(loadAt(10, 40, now), map[int32]p2p.PeerLoad{
		1: loadAt(10, 5, now), 2: loadAt(10, 5, now),
	}, map[int32]bool{1: true, 2: true}, true)
	peer, ok := policy.RedirectTarget("hash")
	if !ok {
		t.Fatal("cohesion should trigger redirect when local exceeds peer median")
	}
	if peer.ID != 1 && peer.ID != 2 {
		t.Fatalf("unexpected peer %+v", peer)
	}
	if mc.loadRedirectCohesion.Load() != 1 || mc.loadRedirectAttempts.Load() != 1 {
		t.Fatalf("cohesion counter mismatch: %+v", policy.Status())
	}
}

func TestLoadRedirectPrefersAdvertisedCachePeer(t *testing.T) {
	now := time.Now()
	mc := NewMetricsCollector()
	cfg := common.ConfigurationLoadRedirect{Enabled: true, LocalDiskSaturated: 95, LocalInflightSaturated: 10, CooldownSeconds: 5, CohesionRatio: 2, CohesionMinPeers: 2}
	policy := newLoadRedirectPolicy(cfg, loadRedirectDeps{
		self: 0, cmap: redirectTestCmap(), rf: 3,
		localLoad: func() p2p.PeerLoad { return loadAt(99, 100, now) },
		peerLoad: func(id int32) (p2p.PeerLoad, bool) {
			if id == 1 {
				return loadAt(10, 1, now), true
			}
			return loadAt(10, 5, now), true
		},
		peerAlive: func(int32) bool { return true },
		peerCache: func(id int32) []string {
			if id == 2 {
				return []string{"hash"}
			}
			return nil
		},
		metrics: mc, nodes: 3,
	})
	peer, ok := policy.RedirectTarget("hash")
	if !ok || peer.ID != 2 {
		t.Fatalf("expected cached advertiser peer 2, got %+v ok=%v", peer, ok)
	}
}

func TestWireCacheAndRedirectDisabledNoop(t *testing.T) {
	rt := &daemonRuntime{cfg: common.Configuration{}, metrics: NewMetricsCollector()}
	rt.wireCacheAndRedirect(nil)
	if rt.rebuildSrc != nil {
		t.Fatal("no-op wiring must not set redirect policy")
	}
}

func TestLoadRedirectNoPlacementPeerRejected(t *testing.T) {
	now := time.Now()
	mc := NewMetricsCollector()
	cfg := common.ConfigurationLoadRedirect{Enabled: true, LocalDiskSaturated: 95, LocalInflightSaturated: 10, CooldownSeconds: 5, CohesionRatio: 2, CohesionMinPeers: 2}
	cmap := &common.ClusterMap{Nodes: []*common.Node{{ID: 0, Weight: 1}}}
	policy := newLoadRedirectPolicy(cfg, loadRedirectDeps{
		self: 0, cmap: cmap, rf: 1,
		localLoad: func() p2p.PeerLoad { return loadAt(99, 100, now) },
		peerLoad:  func(int32) (p2p.PeerLoad, bool) { return p2p.PeerLoad{}, false },
		metrics:   mc, nodes: 1,
	})
	if _, ok := policy.RedirectTarget("hash"); ok {
		t.Fatal("single-node placement must reject")
	}
	if mc.loadRedirectRejections.Load() != 1 {
		t.Fatal("rejection must count")
	}
}
