package p2p

import (
	"math"
	"sync"
	"time"
)

// Phi-accrual failure detection bounds (#1459).
const (
	PhiModeOff     = "off"
	PhiModeWarn    = "warn"
	PhiModeEnforce = "enforce"

	DefaultPhiWindowSize = 100
	DefaultPhiMinSamples = 8
	DefaultPhiThreshold  = 8.0

	MinPhiWindowSize = 16
	MaxPhiWindowSize = 512
	MinPhiMinSamples = 2
	MaxPhiMinSamples = 64
	MinPhiThreshold  = 1.0
	MaxPhiThreshold  = 20.0

	// MaxPhiTrackedPeers bounds tracker memory (Rule 32).
	MaxPhiTrackedPeers = 256
	// MaxPhiScore caps the score so telemetry and logs stay finite.
	MaxPhiScore = 20.0
)

// PhiConfig configures the phi-accrual tracker. Mode "off" creates no tracker.
type PhiConfig struct {
	Mode       string
	WindowSize int
	MinSamples int
	Threshold  float64
}

func (c PhiConfig) normalized() PhiConfig {
	if c.Mode == "" {
		c.Mode = PhiModeOff
	}
	if c.WindowSize < MinPhiWindowSize {
		c.WindowSize = DefaultPhiWindowSize
	}
	if c.WindowSize > MaxPhiWindowSize {
		c.WindowSize = MaxPhiWindowSize
	}
	if c.MinSamples < MinPhiMinSamples {
		c.MinSamples = DefaultPhiMinSamples
	}
	if c.MinSamples > MaxPhiMinSamples {
		c.MinSamples = MaxPhiMinSamples
	}
	if c.MinSamples > c.WindowSize {
		c.MinSamples = c.WindowSize
	}
	if math.IsNaN(c.Threshold) || math.IsInf(c.Threshold, 0) || c.Threshold < MinPhiThreshold {
		c.Threshold = DefaultPhiThreshold
	}
	if c.Threshold > MaxPhiThreshold {
		c.Threshold = MaxPhiThreshold
	}
	return c
}

// PhiDecision is one peer evaluation result from the suspicion sweep.
type PhiDecision struct {
	Phi     float64
	Crossed bool
	Suspect bool
}

// PhiStatus is a bounded snapshot for health and metrics telemetry.
type PhiStatus struct {
	Mode       string
	WindowSize int
	MinSamples int
	Threshold  float64
	Scores     map[int32]float64
	Crossings  uint64
	Suspicions uint64
}

type phiPeer struct {
	intervals []time.Duration
	next      int
	last      time.Time
	hasLast   bool
	above     bool
	latched   bool
}

type phiTracker struct {
	mu         sync.Mutex
	cfg        PhiConfig
	peers      map[int32]*phiPeer
	crossings  uint64
	suspicions uint64
}

func newPhiTracker(cfg PhiConfig) *phiTracker {
	cfg = cfg.normalized()
	return &phiTracker{cfg: cfg, peers: make(map[int32]*phiPeer)}
}

// Observe records a liveness contact for peer. The first contact starts the
// arrival clock; subsequent contacts add a bounded inter-arrival sample.
func (t *phiTracker) Observe(peerID int32, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	p := t.peers[peerID]
	if p == nil {
		if len(t.peers) >= MaxPhiTrackedPeers {
			return
		}
		p = &phiPeer{intervals: make([]time.Duration, 0, t.cfg.WindowSize)}
		t.peers[peerID] = p
	}
	if p.hasLast {
		if d := now.Sub(p.last); d > 0 {
			if len(p.intervals) < t.cfg.WindowSize {
				p.intervals = append(p.intervals, d)
			} else {
				p.intervals[p.next] = d
				p.next = (p.next + 1) % t.cfg.WindowSize
			}
		}
	}
	p.last = now
	p.hasLast = true
}

// scoreLocked computes phi from the current normal inter-arrival model.
func (t *phiTracker) scoreLocked(p *phiPeer, now time.Time) float64 {
	n := len(p.intervals)
	if n < t.cfg.MinSamples || !p.hasLast {
		return 0
	}
	var sum float64
	for _, d := range p.intervals {
		sum += float64(d)
	}
	mean := sum / float64(n)
	var sq float64
	for _, d := range p.intervals {
		diff := float64(d) - mean
		sq += diff * diff
	}
	stddev := math.Sqrt(sq / float64(n))
	if stddev < float64(time.Millisecond) {
		stddev = float64(time.Millisecond)
	}
	elapsed := float64(now.Sub(p.last))
	x := (elapsed - mean) / stddev
	q := 0.5 * math.Erfc(x/math.Sqrt2)
	if q <= 0 {
		return MaxPhiScore
	}
	phi := -math.Log10(q)
	if phi < 0 {
		return 0
	}
	if phi > MaxPhiScore {
		return MaxPhiScore
	}
	return phi
}

// Evaluate scores a peer and applies crossing/hysteresis state. In enforce
// mode it returns Suspect at most once until phi drops below threshold/2.
func (t *phiTracker) Evaluate(peerID int32, now time.Time, enforce bool) PhiDecision {
	t.mu.Lock()
	defer t.mu.Unlock()
	p := t.peers[peerID]
	if p == nil {
		return PhiDecision{}
	}
	phi := t.scoreLocked(p, now)
	crossed := phi > t.cfg.Threshold
	if crossed && !p.above {
		t.crossings++
		p.above = true
	} else if !crossed {
		p.above = false
	}
	if phi < t.cfg.Threshold/2 {
		p.latched = false
	}
	suspect := false
	if enforce && crossed && !p.latched {
		p.latched = true
		t.suspicions++
		suspect = true
	}
	return PhiDecision{Phi: phi, Crossed: crossed, Suspect: suspect}
}

// Status returns a bounded telemetry snapshot of the tracker.
func (t *phiTracker) Status(now time.Time) PhiStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	scores := make(map[int32]float64, len(t.peers))
	for id, p := range t.peers {
		scores[id] = t.scoreLocked(p, now)
	}
	return PhiStatus{
		Mode:       t.cfg.Mode,
		WindowSize: t.cfg.WindowSize,
		MinSamples: t.cfg.MinSamples,
		Threshold:  t.cfg.Threshold,
		Scores:     scores,
		Crossings:  t.crossings,
		Suspicions: t.suspicions,
	}
}
