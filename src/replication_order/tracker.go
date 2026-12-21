// Package replication_order implements self-tuning replication-mode ordering
// (issue #1146). It observes per-mode performance and continuously reorders the
// replication mode sequence so better-performing modes are tried first, while
// honoring semantic constraints (e.g. ReplicationNone never precedes a
// replicated mode) and a stability window that prevents thrashing.
//
// A disabled tracker leaves the static config order untouched, so
// replication_order.enabled=false is a zero behavioral change.
package replication_order

import (
	"sort"
	"sync"
	"time"

	"github.com/alsotoes/momo/src/common"
)

// ModeResult captures the observed outcome of using one replication mode.
type ModeResult struct {
	Success   bool  // whether the mode's write/propagation succeeded
	LatencyNs int64 // observed end-to-end latency (0 = not measured)
	Bytes     int64 // bytes transferred (0 = not measured)
	SizeBytes int64 // payload size used for contextual bucket selection
}

// ModeStats holds exponentially-weighted moving-average statistics for one mode.
type ModeStats struct {
	Mode        int
	SuccessRate float64 // EWMA of success (1.0 = every observation succeeded)
	LatencyNs   int64   // EWMA mean latency in nanoseconds
	LatencyP99  int64   // approximate p99 latency in nanoseconds
	Throughput  float64 // EWMA bytes per second
	ErrorRate   float64 // EWMA of failures (1.0 = every observation failed)
	Score       float64 // composite weighted score
	Samples     int     // number of observations
	LastUpdated time.Time
}

// Weights for the composite score. The defaults match the spec:
// 0.4 * success + 0.3 * (1/latency) + 0.2 * throughput - 0.1 * error_rate.
type Weights struct {
	Success    float64
	Latency    float64
	Throughput float64
	Error      float64
}

// DefaultWeights is the spec'd weighting.
var DefaultWeights = Weights{
	Success:    0.4,
	Latency:    0.3,
	Throughput: 0.2,
	Error:      0.1,
}

// DefaultUnmeasuredLatencyPrior is the neutral latency component used before a
// mode has latency observations.
const DefaultUnmeasuredLatencyPrior = 0.5

// TrackerOption configures optional Tracker behavior without changing existing
// NewTracker call sites.
type TrackerOption func(*Tracker)

// WithUnmeasuredLatencyPrior sets the neutral latency score used while a mode
// has no latency samples. Values outside [0,1] are ignored.
func WithUnmeasuredLatencyPrior(prior float64) TrackerOption {
	return func(t *Tracker) {
		if prior >= 0 && prior <= 1 {
			t.unmeasuredLatencyPrior = prior
		}
	}
}

// WithSizeBuckets sets ascending payload-size thresholds for contextual
// ordering. Empty or invalid thresholds leave a single bucket.
func WithSizeBuckets(thresholds []int64) TrackerOption {
	return func(t *Tracker) {
		valid := true
		var prev int64
		for _, v := range thresholds {
			if v <= 0 || v <= prev {
				valid = false
				break
			}
			prev = v
		}
		if !valid {
			return
		}
		t.bucketThresholds = append([]int64(nil), thresholds...)
		t.bucketStats = make(map[int]map[int]*ModeStats)
	}
}

// ewma updates an exponentially weighted moving average with smoothing factor
// alpha (0 < alpha <= 1). A higher alpha reacts faster to new samples.
func ewma(old, sample float64, alpha float64) float64 {
	return alpha*sample + (1.0-alpha)*old
}

// Tracker observes per-mode performance and produces a score-ordered mode list.
type Tracker struct {
	mu                     sync.RWMutex
	modes                  []int
	stats                  map[int]*ModeStats
	weights                Weights
	alpha                  float64
	minSamples             int
	unmeasuredLatencyPrior float64
	bucketThresholds       []int64
	bucketStats            map[int]map[int]*ModeStats
}

// NewTracker builds a tracker over the given modes. modes must be non-empty.
// alpha is the EWMA smoothing factor in (0, 1]; minSamples is the number of
// observations after which a mode's score is considered reliable.
func NewTracker(modes []int, alpha float64, minSamples int, weights Weights, opts ...TrackerOption) *Tracker {
	if alpha <= 0 || alpha > 1 {
		alpha = 0.2
	}
	if minSamples < 1 {
		minSamples = 1
	}
	stats := make(map[int]*ModeStats, len(modes))
	for _, m := range modes {
		stats[m] = &ModeStats{Mode: m}
	}
	t := &Tracker{
		modes:                  append([]int(nil), modes...),
		stats:                  stats,
		weights:                weights,
		alpha:                  alpha,
		minSamples:             minSamples,
		unmeasuredLatencyPrior: DefaultUnmeasuredLatencyPrior,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(t)
		}
	}
	return t
}

// Observe records one measurement for mode and recomputes its score.
func (t *Tracker) Observe(mode int, r ModeResult) {
	t.mu.Lock()
	defer t.mu.Unlock()

	s, ok := t.stats[mode]
	if !ok {
		s = &ModeStats{Mode: mode}
		t.stats[mode] = s
		t.modes = append(t.modes, mode)
	}

	applyObservation(s, r, t.alpha, time.Now())
	if len(t.bucketThresholds) > 0 {
		b := bucketIndex(r.SizeBytes, t.bucketThresholds)
		m := t.bucketStats[b]
		if m == nil {
			m = make(map[int]*ModeStats)
			t.bucketStats[b] = m
		}
		bs := m[mode]
		if bs == nil {
			bs = &ModeStats{Mode: mode}
			m[mode] = bs
		}
		applyObservation(bs, r, t.alpha, time.Now())
		t.recomputeStatsScores(m)
	}

	t.recomputeScores()
}

func applyObservation(s *ModeStats, r ModeResult, alpha float64, now time.Time) {
	s.Samples++
	s.LastUpdated = now

	successSample := 0.0
	if r.Success {
		successSample = 1.0
	}
	s.SuccessRate = ewma(s.SuccessRate, successSample, alpha)
	s.ErrorRate = ewma(s.ErrorRate, 1.0-successSample, alpha)

	if r.LatencyNs > 0 {
		s.LatencyNs = int64(ewma(float64(s.LatencyNs), float64(r.LatencyNs), alpha))
		p99 := s.LatencyNs * 3
		if s.LatencyP99 == 0 {
			s.LatencyP99 = p99
		} else {
			s.LatencyP99 = int64(ewma(float64(s.LatencyP99), float64(p99), alpha))
		}
	}

	if r.Bytes > 0 {
		rate := float64(r.Bytes)
		if r.LatencyNs > 0 {
			rate = float64(r.Bytes) / (float64(r.LatencyNs) / 1e9)
		}
		s.Throughput = ewma(s.Throughput, rate, alpha)
	}
}

func bucketIndex(size int64, thresholds []int64) int {
	for i, threshold := range thresholds {
		if size < threshold {
			return i
		}
	}
	return len(thresholds)
}

// extremes returns the current best latency and throughput across tracked modes.
func (t *Tracker) extremes() (int64, float64) {
	var bestLatency int64
	var bestThroughput float64
	for _, s := range t.stats {
		if s.LatencyNs > 0 && (bestLatency == 0 || s.LatencyNs < bestLatency) {
			bestLatency = s.LatencyNs
		}
		if s.Throughput > bestThroughput {
			bestThroughput = s.Throughput
		}
	}
	return bestLatency, bestThroughput
}

// recomputeScores refreshes every mode's score so normalization extrema always
// reflect the current tracked stats rather than a historical min/max.
func (t *Tracker) recomputeScores() {
	t.recomputeStatsScores(t.stats)
}

func (t *Tracker) recomputeStatsScores(stats map[int]*ModeStats) {
	var bestLatency int64
	var bestThroughput float64
	for _, s := range stats {
		if s.LatencyNs > 0 && (bestLatency == 0 || s.LatencyNs < bestLatency) {
			bestLatency = s.LatencyNs
		}
		if s.Throughput > bestThroughput {
			bestThroughput = s.Throughput
		}
	}
	for _, s := range stats {
		s.Score = t.score(s, bestLatency, bestThroughput)
	}
}

// score computes the composite weighted score for a mode. Each component is
// normalized to [0, 1] so the weights are directly comparable.
func (t *Tracker) score(s *ModeStats, bestLatency int64, bestThroughput float64) float64 {
	if s.Samples == 0 {
		return 0
	}
	latencyScore := t.unmeasuredLatencyPrior
	if s.LatencyNs > 0 && bestLatency > 0 {
		latencyScore = float64(bestLatency) / float64(s.LatencyNs)
		if latencyScore > 1 {
			latencyScore = 1
		}
		if latencyScore < 0 {
			latencyScore = 0
		}
	}

	throughputScore := 0.0
	if s.Throughput > 0 && bestThroughput > 0 {
		throughputScore = s.Throughput / bestThroughput
		if throughputScore > 1 {
			throughputScore = 1
		}
	}

	return t.weights.Success*s.SuccessRate +
		t.weights.Latency*latencyScore +
		t.weights.Throughput*throughputScore -
		t.weights.Error*s.ErrorRate
}

// Order returns the modes sorted by composite score descending, then by mode
// id for determinism. Modes with fewer than minSamples observations keep their
// initial position ahead of unobserved modes so a new mode isn't demoted on a
// single sample. The result is stable: equal scores preserve input order.
func (t *Tracker) Order() []int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.orderForStats(t.stats)
}

// OrderForSize returns the score order for the payload size bucket. With no
// configured buckets it falls back to the global order.
func (t *Tracker) OrderForSize(size int64) []int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if len(t.bucketThresholds) == 0 {
		return t.orderForStats(t.stats)
	}
	stats := t.bucketStats[bucketIndex(size, t.bucketThresholds)]
	if len(stats) == 0 {
		return t.orderForStats(t.stats)
	}
	return t.orderForStats(stats)
}

func (t *Tracker) orderForStats(stats map[int]*ModeStats) []int {
	ordered := make([]int, len(t.modes))
	copy(ordered, t.modes)

	reliable := make(map[int]bool)
	for _, m := range t.modes {
		if s, ok := stats[m]; ok && s.Samples >= t.minSamples {
			reliable[m] = true
		}
	}

	sort.SliceStable(ordered, func(i, j int) bool {
		si, sj := stats[ordered[i]], stats[ordered[j]]
		ri, rj := reliable[ordered[i]], reliable[ordered[j]]
		switch {
		case ri && !rj:
			return true
		case !ri && rj:
			return false
		case ri && rj:
			if si.Score != sj.Score {
				return si.Score > sj.Score
			}
		}
		return false
	})
	return applyConstraints(ordered)
}

// IsReliable reports whether mode has at least minSamples observations.
func (t *Tracker) IsReliable(mode int) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	s, ok := t.stats[mode]
	return ok && s.Samples >= t.minSamples
}

// Score returns the latest composite score for mode, or 0 if never observed.
func (t *Tracker) Score(mode int) float64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if s, ok := t.stats[mode]; ok {
		return s.Score
	}
	return 0
}

// Stats returns a copy of the latest statistics for mode.
func (t *Tracker) Stats(mode int) *ModeStats {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if s, ok := t.stats[mode]; ok {
		out := *s
		return &out
	}
	return nil
}

// Modes returns the configured modes in their original config order.
func (t *Tracker) Modes() []int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]int, len(t.modes))
	copy(out, t.modes)
	return out
}

// applyConstraints enforces semantic ordering rules on top of the score rank:
// ReplicationNone (no replication) must never be tried before a replicated
// mode, because degrading to None silently sacrifices durability. Chain and
// Splay may appear in any relative order.
func applyConstraints(order []int) []int {
	out := make([]int, 0, len(order))
	none := make([]int, 0, 1)
	for _, m := range order {
		if m == common.ReplicationNone {
			none = append(none, m)
			continue
		}
		out = append(out, m)
	}
	return append(out, none...)
}

// Decay reduces sample confidence and moves rates toward neutral so stale
// metrics cannot starve a mode forever (#1475). factor must be in (0,1].
func (t *Tracker) Decay(factor float64) {
	t.DecayIdleAt(factor, 0, time.Now())
}

// DecayIdleAt decays only modes idle for at least idleFor before now (#1480).
func (t *Tracker) DecayIdleAt(factor float64, idleFor time.Duration, now time.Time) {
	if factor <= 0 || factor > 1 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	decayStatsMap(t.stats, factor, idleFor, now)
	t.recomputeScores()
	for _, m := range t.bucketStats {
		decayStatsMap(m, factor, idleFor, now)
		t.recomputeStatsScores(m)
	}
}

func decayStatsMap(stats map[int]*ModeStats, factor float64, idleFor time.Duration, now time.Time) {
	for _, s := range stats {
		if s.Samples == 0 || (idleFor > 0 && now.Sub(s.LastUpdated) < idleFor) {
			continue
		}
		decayOneMode(s, factor)
	}
}

func decayOneMode(s *ModeStats, factor float64) {
	s.Samples = int(float64(s.Samples) * (1 - factor))
	if s.Samples < 0 {
		s.Samples = 0
	}
	s.SuccessRate = clampUnitInterval(ewma(s.SuccessRate, 0.5, factor))
	s.ErrorRate = clampUnitInterval(ewma(s.ErrorRate, 0.5, factor))
}

func clampUnitInterval(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// MergeModeDigests merges bounded peer digests into the tracker with
// sample-weighted averages (#1475). Entries with zero samples are ignored.
func (t *Tracker) MergeModeDigests(entries []ModeDigest) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, d := range entries {
		if d.Samples <= 0 {
			continue
		}
		s, ok := t.stats[d.Mode]
		if !ok {
			s = &ModeStats{Mode: d.Mode}
			t.stats[d.Mode] = s
			t.modes = append(t.modes, d.Mode)
		}
		mergeStats(s, d)
	}
	t.recomputeScores()
}

func mergeStats(s *ModeStats, d ModeDigest) {
	in := ModeStats{
		Mode: d.Mode, Samples: d.Samples, SuccessRate: d.SuccessRate,
		ErrorRate: d.ErrorRate, LatencyNs: d.LatencyNs,
		Throughput: d.Throughput, LastUpdated: time.Now(),
	}
	if s.Samples == 0 {
		*s = in
		return
	}
	total := s.Samples + in.Samples
	s.SuccessRate = (s.SuccessRate*float64(s.Samples) + in.SuccessRate*float64(in.Samples)) / float64(total)
	s.ErrorRate = (s.ErrorRate*float64(s.Samples) + in.ErrorRate*float64(in.Samples)) / float64(total)
	s.LatencyNs = (s.LatencyNs*int64(s.Samples) + in.LatencyNs*int64(in.Samples)) / int64(total)
	s.Throughput = (s.Throughput*float64(s.Samples) + in.Throughput*float64(in.Samples)) / float64(total)
	s.LatencyP99 = s.LatencyNs * 3
	s.Samples = total
	s.LastUpdated = time.Now()
}

// Snapshot returns a copy of current stats for persistence.
func (t *Tracker) Snapshot() []ModeStats {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]ModeStats, 0, len(t.stats))
	for _, s := range t.stats {
		if s.Samples > 0 {
			out = append(out, *s)
		}
	}
	return out
}

// Restore replaces stats with a persisted snapshot.
func (t *Tracker) Restore(stats []ModeStats) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, s := range stats {
		copyStats := s
		if cp, ok := t.stats[s.Mode]; ok {
			*cp = copyStats
		} else {
			t.stats[s.Mode] = &copyStats
			t.modes = append(t.modes, s.Mode)
		}
	}
	t.recomputeScores()
}
