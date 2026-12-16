// Package replication_order implements self-tuning replication-mode ordering
// (issue #1146).
package replication_order

import (
	"sync"
	"time"
)

// Reorderer wraps a Tracker with a stability window: the score-ordered mode
// list is only recomputed when reEvaluateInterval has elapsed since the last
// recomputation. This prevents thrashing the replication order on every
// observation while still converging to the best-performing modes.
type Reorderer struct {
	mu           sync.Mutex
	tracker      *Tracker
	interval     time.Duration
	lastReorder  time.Time
	order        []int
	minDelta     float64
	maxChanges   int
	changeWindow time.Duration
	changeTimes  []time.Time
}

// ReordererOption configures optional guardrails.
type ReordererOption func(*Reorderer)

// WithReorderMinScoreDelta sets the hysteresis margin required to overtake.
func WithReorderMinScoreDelta(delta float64) ReordererOption {
	return func(r *Reorderer) {
		if delta >= 0 {
			r.minDelta = delta
		}
	}
}

// WithReorderMaxChanges caps accepted order changes per window.
func WithReorderMaxChanges(limit int, window time.Duration) ReordererOption {
	return func(r *Reorderer) {
		if limit >= 0 {
			r.maxChanges = limit
		}
		if window > 0 {
			r.changeWindow = window
		}
	}
}

// NewReorderer builds a reorderer over tracker. A negative interval defaults
// to ten minutes; zero recomputes on every Order call.
func NewReorderer(tracker *Tracker, interval time.Duration, opts ...ReordererOption) *Reorderer {
	if interval < 0 {
		interval = 10 * time.Minute
	}
	r := &Reorderer{
		tracker:  tracker,
		interval: interval,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	return r
}

// Order returns the current score-ordered mode list, recomputing it if the
// stability window has elapsed since the last recomputation.
func (r *Reorderer) Order() []int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.order == nil || r.interval == 0 || time.Since(r.lastReorder) >= r.interval {
		r.recomputeLocked()
		r.lastReorder = time.Now()
	}
	out := make([]int, len(r.order))
	copy(out, r.order)
	return out
}

// Observe forwards a measurement to the underlying tracker. The next Order()
// call recomputes only if the stability window has elapsed.
func (r *Reorderer) Observe(mode int, result ModeResult) {
	r.tracker.Observe(mode, result)
}

// Score returns the latest composite score for mode.
func (r *Reorderer) Score(mode int) float64 {
	return r.tracker.Score(mode)
}

// Stats returns a copy of the latest statistics for mode, or nil when the mode
// has never been observed.
func (r *Reorderer) Stats(mode int) *ModeStats {
	return r.tracker.Stats(mode)
}

// Modes returns the configured modes in their original config order.
func (r *Reorderer) Modes() []int {
	return r.tracker.Modes()
}

func equalOrder(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// acceptChange applies the circuit breaker: maxChanges accepted changes per
// changeWindow. maxChanges == 0 disables the breaker.
func (r *Reorderer) acceptChange() bool {
	if r.maxChanges <= 0 {
		return true
	}
	now := time.Now()
	cutoff := now.Add(-r.changeWindow)
	kept := r.changeTimes[:0]
	for _, t := range r.changeTimes {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	r.changeTimes = kept
	if len(r.changeTimes) >= r.maxChanges {
		return false
	}
	r.changeTimes = append(r.changeTimes, now)
	return true
}

// applyHysteresis replays the candidate order against the current order using
// adjacent overtakes; a challenger must have enough samples and exceed the
// incumbent by minDelta.
func (r *Reorderer) applyHysteresis(current, candidate []int) []int {
	out := append([]int(nil), current...)
	for _, m := range candidate {
		if !containsMode(out, m) {
			out = append(out, m)
		}
	}
	for target, mode := range candidate {
		pos := indexOfMode(out, mode)
		if pos < 0 {
			continue
		}
		for pos > target {
			challenger, incumbent := out[pos], out[pos-1]
			if !r.overtakes(challenger, incumbent) {
				break
			}
			out[pos-1], out[pos] = out[pos], out[pos-1]
			pos--
		}
	}
	return out
}

func (r *Reorderer) overtakes(challenger, incumbent int) bool {
	if !r.tracker.IsReliable(challenger) {
		return false
	}
	stC := r.tracker.Stats(challenger)
	if stC == nil {
		return false
	}
	if !r.tracker.IsReliable(incumbent) {
		return true
	}
	stI := r.tracker.Stats(incumbent)
	if stI == nil {
		return true
	}
	return stC.Score >= stI.Score+r.minDelta
}

func containsMode(order []int, mode int) bool { return indexOfMode(order, mode) >= 0 }

func indexOfMode(order []int, mode int) int {
	for i, m := range order {
		if m == mode {
			return i
		}
	}
	return -1
}

func (r *Reorderer) recomputeLocked() {
	candidate := r.tracker.Order()
	if r.order == nil {
		base := r.tracker.Modes()
		switch {
		case equalOrder(candidate, base):
			r.order = candidate
		case r.acceptChange():
			recordOrderChange()
			r.order = candidate
		default:
			r.order = base
		}
		return
	}
	proposed := candidate
	if r.minDelta > 0 {
		proposed = r.applyHysteresis(r.order, candidate)
	}
	if !equalOrder(r.order, proposed) && r.acceptChange() {
		recordOrderChange()
		r.order = proposed
	}
}

// MergeModeDigests merges peer digest entries into the tracker.
func (r *Reorderer) MergeModeDigests(entries []ModeDigest) {
	r.tracker.MergeModeDigests(entries)
}

// Decay decays stale stats toward neutral.
func (r *Reorderer) Decay(factor float64) {
	r.tracker.Decay(factor)
}

// DecayIdleAt decays only modes idle for at least idleFor (#1480).
func (r *Reorderer) DecayIdleAt(factor float64, idleFor time.Duration, now time.Time) {
	r.tracker.DecayIdleAt(factor, idleFor, now)
}

// Snapshot returns tracker stats for persistence.
func (r *Reorderer) Snapshot() []ModeStats {
	return r.tracker.Snapshot()
}

// Restore replaces tracker stats from persisted data.
func (r *Reorderer) Restore(stats []ModeStats) {
	r.tracker.Restore(stats)
}

// OrderForSize returns the score order for a payload size bucket.
func (r *Reorderer) OrderForSize(size int64) []int {
	return r.tracker.OrderForSize(size)
}
