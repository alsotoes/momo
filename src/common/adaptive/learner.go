// Package adaptive holds the shared learning primitives used by Momo's
// self-tuning components: exponentially weighted mean/variance tracking with
// explicit sample counts. Callers own the policy (clamps, hysteresis,
// persistence); this package owns the math.
package adaptive

import (
	"math"
	"sync"
)

// defaultAlpha is the smoothing factor used when a caller passes an invalid one.
const defaultAlpha = 0.2

// EWMALearner tracks a smoothed mean and variance of a stream of samples.
// It is safe for concurrent use. Non-finite samples are ignored.
type EWMALearner struct {
	mu       sync.Mutex
	alpha    float64
	samples  int
	mean     float64
	variance float64
}

// NewEWMALearner builds a learner with the given smoothing factor in (0,1].
// An out-of-range alpha falls back to 0.2.
func NewEWMALearner(alpha float64) *EWMALearner {
	if alpha <= 0 || alpha > 1 {
		alpha = defaultAlpha
	}
	return &EWMALearner{alpha: alpha}
}

// Add records one sample.
func (l *EWMALearner) Add(v float64) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.samples == 0 {
		l.mean = v
		l.variance = 0
		l.samples = 1
		return
	}
	delta := v - l.mean
	l.mean += l.alpha * delta
	l.variance = (1 - l.alpha) * (l.variance + l.alpha*delta*delta)
	if l.samples < math.MaxInt32 {
		l.samples++
	}
}

// Mean returns the smoothed mean and the number of samples seen.
func (l *EWMALearner) Mean() (float64, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.mean, l.samples
}

// StdDev returns the smoothed standard deviation.
func (l *EWMALearner) StdDev() float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return math.Sqrt(l.variance)
}
