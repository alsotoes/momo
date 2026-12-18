package p2p

import (
	"math"
	"sync"
	"testing"
	"time"

	"go.uber.org/goleak"
)

func TestPhiTrackerInsufficientSamples(t *testing.T) {
	tr := newPhiTracker(PhiConfig{Mode: PhiModeWarn, WindowSize: 16, MinSamples: 4, Threshold: 8})
	now := time.Unix(1000, 0)
	for i := 0; i < 4; i++ {
		tr.Observe(2, now.Add(time.Duration(i)*100*time.Millisecond))
	}
	// 4 observations produce only 3 intervals, below MinSamples=4.
	if phi := tr.Evaluate(2, now.Add(500*time.Millisecond), false).Phi; phi != 0 {
		t.Fatalf("phi below min samples = %v, want 0", phi)
	}
}

func TestPhiTrackerHealthyAndDelayed(t *testing.T) {
	tr := newPhiTracker(PhiConfig{Mode: PhiModeWarn, WindowSize: 32, MinSamples: 4, Threshold: 8})
	base := time.Unix(1000, 0)
	observations := 20
	for i := 0; i < observations; i++ {
		// Healthy deterministic jitter +/- 3ms around 100ms.
		jitter := time.Duration((i%3)-1) * 3 * time.Millisecond
		tr.Observe(2, base.Add(time.Duration(i)*(100*time.Millisecond)+jitter))
	}
	next := base.Add(time.Duration(observations-1)*100*time.Millisecond + 100*time.Millisecond)
	healthy := tr.Evaluate(2, next, false)
	if healthy.Phi >= 8 || healthy.Crossed {
		t.Fatalf("healthy jitter exceeded threshold: phi=%.3f crossed=%v", healthy.Phi, healthy.Crossed)
	}
	// No contact for one second: phi must rise above threshold and stay finite.
	delayed := tr.Evaluate(2, next.Add(time.Second), false)
	if delayed.Phi <= 8 || math.IsInf(delayed.Phi, 0) || math.IsNaN(delayed.Phi) || delayed.Phi > MaxPhiScore {
		t.Fatalf("delayed phi = %v, want finite > 8", delayed.Phi)
	}
	if !delayed.Crossed {
		t.Fatal("delayed phi must be marked crossed")
	}
}

func TestPhiTrackerEnforceHysteresis(t *testing.T) {
	tr := newPhiTracker(PhiConfig{Mode: PhiModeEnforce, WindowSize: 16, MinSamples: 4, Threshold: 8})
	base := time.Unix(1000, 0)
	for i := 0; i < 12; i++ {
		tr.Observe(2, base.Add(time.Duration(i)*100*time.Millisecond))
	}
	last := base.Add(11 * 100 * time.Millisecond)
	first := tr.Evaluate(2, last.Add(2*time.Second), true)
	if !first.Suspect {
		t.Fatalf("expected first phi suspicion, got %+v", first)
	}
	// Latch prevents repeated suspicion while phi remains high.
	second := tr.Evaluate(2, last.Add(2*time.Second), true)
	if second.Suspect {
		t.Fatalf("latched peer re-suspected immediately: %+v", second)
	}
	st := tr.Status(last.Add(2 * time.Second))
	if st.Crossings != 1 || st.Suspicions != 1 {
		t.Fatalf("counters = crossings %d suspicions %d, want 1/1", st.Crossings, st.Suspicions)
	}
	// Recovery: fresh contacts reset interval stats and clear latch below threshold/2.
	newBase := last.Add(3 * time.Second)
	for i := 0; i < 12; i++ {
		tr.Observe(2, newBase.Add(time.Duration(i)*100*time.Millisecond))
	}
	low := tr.Evaluate(2, newBase.Add(12*100*time.Millisecond), true)
	if low.Phi >= 4 {
		t.Fatalf("recovered phi = %.3f, want < threshold/2", low.Phi)
	}
}

func TestPhiTrackerBounds(t *testing.T) {
	tr := newPhiTracker(PhiConfig{Mode: PhiModeWarn, WindowSize: 16, MinSamples: 2, Threshold: 8})
	base := time.Unix(1000, 0)
	for id := int32(0); id < MaxPhiTrackedPeers+50; id++ {
		for i := 0; i < 30; i++ {
			tr.Observe(id, base.Add(time.Duration(i)*time.Millisecond))
		}
	}
	if len(tr.peers) > MaxPhiTrackedPeers {
		t.Fatalf("tracked peers = %d, cap %d", len(tr.peers), MaxPhiTrackedPeers)
	}
	if len(tr.peers[0].intervals) > 16 {
		t.Fatalf("window = %d, cap 16", len(tr.peers[0].intervals))
	}
	if tr.peers[MaxPhiTrackedPeers] != nil {
		t.Fatal("peer beyond cap must not be tracked")
	}
}

func TestPhiEvaluationSyntheticComparison(t *testing.T) {
	// Deterministic healthy jitter: zero false positives.
	healthy := newPhiTracker(PhiConfig{Mode: PhiModeWarn, WindowSize: 64, MinSamples: 8, Threshold: 8})
	base := time.Unix(2000, 0)
	for i := 0; i < 64; i++ {
		jitter := time.Duration((i%5)-2) * 2 * time.Millisecond
		healthy.Observe(1, base.Add(time.Duration(i)*100*time.Millisecond+jitter))
	}
	falsePositives := 0
	for i := 64; i < 74; i++ {
		jitter := time.Duration((i%5)-2) * 2 * time.Millisecond
		at := base.Add(time.Duration(i)*100*time.Millisecond + jitter)
		if healthy.Evaluate(1, at, false).Crossed {
			falsePositives++
		}
		healthy.Observe(1, at)
	}
	if falsePositives != 0 {
		t.Fatalf("healthy jitter false positives = %d, want 0", falsePositives)
	}

	// Unhealthy: contacts stop; compare phi detection against a 1s timeout.
	dead := newPhiTracker(PhiConfig{Mode: PhiModeWarn, WindowSize: 64, MinSamples: 8, Threshold: 8})
	for i := 0; i < 32; i++ {
		dead.Observe(2, base.Add(time.Duration(i)*100*time.Millisecond))
	}
	last := base.Add(31 * 100 * time.Millisecond)
	const timeout = time.Second
	phiAt := time.Duration(0)
	for elapsed := 50 * time.Millisecond; elapsed <= 2*time.Second; elapsed += 5 * time.Millisecond {
		if dead.Evaluate(2, last.Add(elapsed), false).Crossed {
			phiAt = elapsed
			break
		}
	}
	if phiAt == 0 || phiAt >= timeout {
		t.Fatalf("phi detection latency = %v, want > 0 and < timeout %v", phiAt, timeout)
	}
}

func TestPhiTrackerConcurrentObserveEvaluate(t *testing.T) {
	defer goleak.VerifyNone(t)
	tr := newPhiTracker(PhiConfig{Mode: PhiModeWarn, WindowSize: 64, MinSamples: 4, Threshold: 8})
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			now := time.Unix(3000, 0)
			for i := 0; i < 200; i++ {
				select {
				case <-stop:
					return
				default:
				}
				tr.Observe(2, now.Add(time.Duration(i)*time.Millisecond))
			}
		}()
	}
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				tr.Evaluate(2, time.Now(), false)
				tr.Status(time.Now())
			}
		}()
	}
	wg.Wait()
	if st := tr.Status(time.Now()); st.Crossings+st.Suspicions == 0 && st.Mode != PhiModeWarn {
		t.Fatalf("unexpected status: %+v", st)
	}
}

func TestGossiperPhiWarnAndEnforceIntegration(t *testing.T) {
	cfg := DefaultGossipConfig(1)
	cfg.SuspicionTimeout = time.Hour
	cfg.Phi = PhiConfig{Mode: PhiModeWarn, WindowSize: 16, MinSamples: 4, Threshold: 8}
	tr := newLoadTransport(2)
	tr.pm.Get(2).SetState(PeerStateAlive)
	g := NewGossiper(cfg, tr)
	base := time.Unix(4000, 0)
	for i := 0; i < 10; i++ {
		g.phi.Observe(2, base.Add(time.Duration(i)*100*time.Millisecond))
	}
	g.phi.mu.Lock()
	g.phi.peers[2].last = time.Now().Add(-2 * time.Second)
	g.phi.mu.Unlock()
	g.checkSuspicion()
	if got := tr.pm.Get(2).State(); got != PeerStateAlive {
		t.Fatalf("warn mode changed peer state to %d", got)
	}
	if st := g.PhiStatus(); st.Crossings == 0 {
		t.Fatalf("warn mode did not record crossing: %+v", st)
	}

	cfgEnforce := cfg
	cfgEnforce.Phi.Mode = PhiModeEnforce
	tr2 := newLoadTransport(2)
	tr2.pm.Get(2).SetState(PeerStateAlive)
	g2 := NewGossiper(cfgEnforce, tr2)
	for i := 0; i < 10; i++ {
		g2.phi.Observe(2, base.Add(time.Duration(i)*100*time.Millisecond))
	}
	g2.phi.mu.Lock()
	g2.phi.peers[2].last = time.Now().Add(-2 * time.Second)
	g2.phi.mu.Unlock()
	g2.checkSuspicion()
	if got := tr2.pm.Get(2).State(); got != PeerStateSuspect {
		t.Fatalf("enforce mode state = %d, want suspect", got)
	}
	// Simulate a recovery to ALIVE while phi is still latched/high: no immediate re-suspect.
	tr2.pm.Get(2).SetState(PeerStateAlive)
	g2.checkSuspicion()
	if got := tr2.pm.Get(2).State(); got != PeerStateAlive {
		t.Fatalf("latched peer re-suspended: state %d", got)
	}
	if g2.PhiStatus().Mode != PhiModeEnforce || g2.PhiStatus().Suspicions != 1 {
		t.Fatalf("enforce status = %+v", g2.PhiStatus())
	}
}

func TestGossiperPhiOffCreatesNoTracker(t *testing.T) {
	g := NewGossiper(DefaultGossipConfig(1), newLoadTransport(2))
	if g.phi != nil {
		t.Fatal("off mode must not create a phi tracker")
	}
	if st := g.PhiStatus(); st.Mode != PhiModeOff {
		t.Fatalf("off status mode = %q", st.Mode)
	}
}
