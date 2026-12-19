package server

import (
	"log"
	"sort"
	"sync"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/p2p"
	"github.com/alsotoes/momo/src/storage"
)

const (
	loadRedirectMaxReportAge = 60 * time.Second
)

// loadRedirectPolicy is the bounded load-aware read redirection policy
// (#1451). It redirects reads only when the local node is saturated (or
// exceeds peer median by cohesion_ratio) and an alive, healthy replica in the
// blob's placement is available. Candidate search is bounded by placement
// size; cooldown memory is bounded by the daemon count.
type loadRedirectPolicy struct {
	cfg        common.ConfigurationLoadRedirect
	self       int
	cmap       *common.ClusterMap
	rf         int
	localLoad  func() p2p.PeerLoad
	peerLoad   func(int32) (p2p.PeerLoad, bool)
	peerAlive  func(int32) bool
	peerCache  func(int32) []string
	metrics    *MetricsCollector
	mu         sync.Mutex
	cooldownAt []time.Time
	now        func() time.Time
}

type loadRedirectDeps struct {
	self      int
	cmap      *common.ClusterMap
	rf        int
	localLoad func() p2p.PeerLoad
	peerLoad  func(int32) (p2p.PeerLoad, bool)
	peerAlive func(int32) bool
	peerCache func(int32) []string
	metrics   *MetricsCollector
	nodes     int
}

func newLoadRedirectPolicy(cfg common.ConfigurationLoadRedirect, d loadRedirectDeps) *loadRedirectPolicy {
	nodes := d.nodes
	if nodes < 1 {
		nodes = 1
	}
	return &loadRedirectPolicy{
		cfg: cfg, self: d.self, cmap: d.cmap, rf: d.rf,
		localLoad: d.localLoad, peerLoad: d.peerLoad, peerAlive: d.peerAlive,
		peerCache: d.peerCache, metrics: d.metrics, cooldownAt: make([]time.Time, nodes), now: time.Now,
	}
}

func (p *loadRedirectPolicy) reject() (storage.Peer, bool) {
	if p.metrics != nil {
		p.metrics.IncLoadRedirectRejections()
	}
	return storage.Peer{}, false
}

func loadReportFresh(load p2p.PeerLoad, now time.Time) bool {
	if load.UpdatedUnixNano <= 0 {
		return false
	}
	age := now.Sub(time.Unix(0, load.UpdatedUnixNano))
	return age >= -time.Second && age <= loadRedirectMaxReportAge
}

func (p *loadRedirectPolicy) saturated(load p2p.PeerLoad) bool {
	return float64(load.DiskUsedPercent) >= p.cfg.LocalDiskSaturated ||
		int(load.InflightRequests) >= p.cfg.LocalInflightSaturated
}

// peerMedianInflight returns the median in-flight count of fresh, alive peer
// reports and whether at least CohesionMinPeers reports were available.
func (p *loadRedirectPolicy) peerMedianInflight(now time.Time) (float64, bool) {
	if p.cmap == nil || p.peerLoad == nil {
		return 0, false
	}
	vals := make([]int, 0, len(p.cmap.Nodes))
	for _, n := range p.cmap.Nodes {
		if n == nil || n.ID == p.self {
			continue
		}
		if p.peerAlive != nil && !p.peerAlive(int32(n.ID)) {
			continue
		}
		load, ok := p.peerLoad(int32(n.ID))
		if !ok || !loadReportFresh(load, now) {
			continue
		}
		vals = append(vals, int(load.InflightRequests))
	}
	if len(vals) < p.cfg.CohesionMinPeers || len(vals) == 0 {
		return 0, false
	}
	sort.Ints(vals)
	return float64(vals[len(vals)/2]), true
}

// shouldRedirect reports whether this node is saturated and whether the
// decision came from cohesion with peer median load.
func (p *loadRedirectPolicy) shouldRedirect(local p2p.PeerLoad, now time.Time) (bool, bool) {
	if p.saturated(local) {
		return true, false
	}
	if p.cfg.CohesionRatio <= 0 {
		return false, false
	}
	median, ok := p.peerMedianInflight(now)
	if !ok || median < 0 || local.InflightRequests == 0 {
		return false, false
	}
	if float64(local.InflightRequests) >= p.cfg.CohesionRatio*median {
		return true, true
	}
	return false, false
}

func (p *loadRedirectPolicy) inCooldown(id int, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return id < len(p.cooldownAt) && now.Before(p.cooldownAt[id])
}

// candidateLoad validates one placement peer as a redirect target and reports
// whether it has a fresh, alive, healthy load report that reduces load skew.
func (p *loadRedirectPolicy) candidateLoad(id int32, local p2p.PeerLoad, now time.Time) (p2p.PeerLoad, bool) {
	if p.peerAlive != nil && !p.peerAlive(id) {
		return p2p.PeerLoad{}, false
	}
	load, ok := p.peerLoad(id)
	if !ok || !loadReportFresh(load, now) || p.saturated(load) || p.inCooldown(int(id), now) {
		return p2p.PeerLoad{}, false
	}
	if load.InflightRequests >= local.InflightRequests && float64(load.DiskUsedPercent) >= float64(local.DiskUsedPercent) {
		return p2p.PeerLoad{}, false
	}
	return load, true
}

func candidateScore(load p2p.PeerLoad) uint32 {
	if uint32(load.DiskUsedPercent) > load.InflightRequests {
		return uint32(load.DiskUsedPercent)
	}
	return load.InflightRequests
}

func (p *loadRedirectPolicy) selectPeer(hash string, local p2p.PeerLoad, now time.Time) (*common.Node, p2p.PeerLoad, bool) {
	placement, err := p.cmap.Placement(hash, p.rf)
	if err != nil {
		return nil, p2p.PeerLoad{}, false
	}
	var best *common.Node
	var bestLoad p2p.PeerLoad
	bestScore := ^uint32(0)
	bestCached := false
	for _, n := range placement {
		if n == nil || n.ID == p.self {
			continue
		}
		load, ok := p.candidateLoad(int32(n.ID), local, now)
		if !ok {
			continue
		}
		cached := p.advertises(n.ID, hash)
		score := candidateScore(load)
		if best == nil || (cached && !bestCached) || (cached == bestCached && score < bestScore) {
			best, bestLoad, bestScore, bestCached = n, load, score, cached
		}
	}
	return best, bestLoad, best != nil
}

// advertises reports whether peerID advertised cached hash in its last MsgCache.
func (p *loadRedirectPolicy) advertises(peerID int, hash string) bool {
	if p.peerCache == nil {
		return false
	}
	for _, h := range p.peerCache(int32(peerID)) {
		if h == hash {
			return true
		}
	}
	return false
}

// RedirectTarget implements readRedirectPolicy. It attempts at most one hop:
// only a saturated (or cohesion-skewed) local node redirects, and the chosen
// target must itself be healthy and alive. Unknown/unsafe candidates are
// rejected; storage falls back to local reads on any fetch failure.
func (p *loadRedirectPolicy) RedirectTarget(hash string) (storage.Peer, bool) {
	if p == nil || !p.cfg.Enabled || p.cmap == nil || p.localLoad == nil || p.peerLoad == nil {
		return storage.Peer{}, false
	}
	now := p.now()
	local := p.localLoad()
	saturated, cohesion := p.shouldRedirect(local, now)
	if !saturated {
		return storage.Peer{}, false
	}
	best, bestLoad, ok := p.selectPeer(hash, local, now)
	if !ok {
		return p.reject()
	}
	p.mu.Lock()
	if best.ID < len(p.cooldownAt) {
		p.cooldownAt[best.ID] = now.Add(time.Duration(p.cfg.CooldownSeconds) * time.Second)
	}
	p.mu.Unlock()
	if p.metrics != nil {
		p.metrics.IncLoadRedirectAttempts()
		if cohesion {
			p.metrics.IncLoadRedirectCohesion()
		}
	}
	log.Printf("AUDIT: load redirect of %s from node %d to peer %d (target inflight=%d disk=%d%%, local inflight=%d disk=%d%%)",
		common.SanitizeLog(hash), p.self, best.ID, bestLoad.InflightRequests, bestLoad.DiskUsedPercent, local.InflightRequests, local.DiskUsedPercent)
	return storage.Peer{ID: best.ID, Domain: best.Domain}, true
}

// LoadRedirectStatus is the bounded health/metrics snapshot for #1451.
type LoadRedirectStatus struct {
	Enabled          bool
	Attempts         uint64
	Successes        uint64
	Fallbacks        uint64
	Rejections       uint64
	Cohesion         uint64
	CooldownSeconds  int
	CohesionRatio    float64
	CohesionMinPeers int
}

func (p *loadRedirectPolicy) Status() LoadRedirectStatus {
	if p == nil {
		return LoadRedirectStatus{}
	}
	st := LoadRedirectStatus{
		Enabled:          p != nil && p.cfg.Enabled,
		CooldownSeconds:  p.cfg.CooldownSeconds,
		CohesionRatio:    p.cfg.CohesionRatio,
		CohesionMinPeers: p.cfg.CohesionMinPeers,
	}
	if p != nil && p.metrics != nil {
		st.Attempts = p.metrics.loadRedirectAttempts.Load()
		st.Successes = p.metrics.loadRedirectSuccesses.Load()
		st.Fallbacks = p.metrics.loadRedirectFallbacks.Load()
		st.Rejections = p.metrics.loadRedirectRejections.Load()
		st.Cohesion = p.metrics.loadRedirectCohesion.Load()
	}
	return st
}

// ReportRedirect accounts a redirect outcome after the fetch attempt.
func (p *loadRedirectPolicy) ReportRedirect(peer storage.Peer, ok bool) {
	if p == nil || p.metrics == nil {
		return
	}
	if ok {
		p.metrics.IncLoadRedirectSuccesses()
		return
	}
	p.metrics.IncLoadRedirectFallbacks()
	log.Printf("AUDIT: load redirect to peer %d failed; falling back to local read", peer.ID)
}
