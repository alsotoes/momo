package server

import (
	"context"
	"fmt"
	"log"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
	"github.com/alsotoes/momo/src/metrics"
	"github.com/alsotoes/momo/src/storage"
)

// autoDrainHealth is one bounded self-drain health sample (#1450).
type autoDrainHealth struct {
	DiskPercent   float64
	MemoryPercent float64
	Goroutines    int
	ReadLatencyMs float64
}

// AutoDrainStatus is the bounded health/metrics snapshot for #1450.
type AutoDrainStatus struct {
	Enabled              bool    `json:"enabled"`
	Draining             bool    `json:"draining"`
	Triggered            uint64  `json:"triggered"`
	Completed            uint64  `json:"completed"`
	Aborted              uint64  `json:"aborted"`
	ConsecutiveUnhealthy int     `json:"consecutive_unhealthy"`
	LastReason           string  `json:"last_reason,omitempty"`
	DiskPercent          float64 `json:"disk_percent"`
	MemoryPercent        float64 `json:"memory_percent"`
	Goroutines           int     `json:"goroutines"`
	ReadLatencyMs        float64 `json:"read_latency_ms"`
	SustainSamples       int     `json:"sustain_samples"`
	CooldownSeconds      int     `json:"cooldown_seconds"`
	TimeoutSeconds       int     `json:"timeout_seconds"`
}

// autoDrainController implements hysteresis-based apoptosis-style self-drain.
// It samples bounded health signals, requires sustain_samples consecutive bad
// samples, drains only after cooldown, migrates under a bounded timeout, and
// aborts safely (restoring placement and read serving) on error/timeout.
type autoDrainController struct {
	cfg         common.ConfigurationAutoDrain
	sample      func() (autoDrainHealth, bool)
	markDrained func(bool)
	migrate     func(context.Context) error
	onComplete  func()
	now         func() time.Time
	metrics     *MetricsCollector

	mu         sync.Mutex
	streak     int
	lastAbort  time.Time
	lastReason string
	lastHealth autoDrainHealth
	draining   atomic.Bool
	triggered  atomic.Uint64
	completed  atomic.Uint64
	aborted    atomic.Uint64
}

func newAutoDrainController(cfg common.ConfigurationAutoDrain, sample func() (autoDrainHealth, bool), markDrained func(bool), migrate func(context.Context) error, onComplete func(), metrics *MetricsCollector) *autoDrainController {
	return &autoDrainController{
		cfg: cfg, sample: sample, markDrained: markDrained, migrate: migrate,
		onComplete: onComplete, now: time.Now, metrics: metrics,
	}
}

func (c *autoDrainController) Draining() bool { return c != nil && c.draining.Load() }

// thresholdReason returns a non-empty reason when a signal exceeds its
// threshold. Zero latency threshold disables that signal.
func (c *autoDrainController) thresholdReason(h autoDrainHealth) string {
	if h.DiskPercent >= c.cfg.DiskPercent {
		return fmt.Sprintf("disk %.1f%% >= %.1f%%", h.DiskPercent, c.cfg.DiskPercent)
	}
	if h.MemoryPercent >= c.cfg.MemoryPercent {
		return fmt.Sprintf("memory %.1f%% >= %.1f%%", h.MemoryPercent, c.cfg.MemoryPercent)
	}
	if h.Goroutines >= c.cfg.GoroutineCount {
		return fmt.Sprintf("goroutines %d >= %d", h.Goroutines, c.cfg.GoroutineCount)
	}
	if c.cfg.ReadLatencyMs > 0 && h.ReadLatencyMs >= c.cfg.ReadLatencyMs {
		return fmt.Sprintf("read latency %.1fms >= %.1fms", h.ReadLatencyMs, c.cfg.ReadLatencyMs)
	}
	return ""
}

func (c *autoDrainController) validHealth(h autoDrainHealth) bool {
	vals := []float64{h.DiskPercent, h.MemoryPercent, h.ReadLatencyMs, float64(h.Goroutines)}
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return false
		}
	}
	return true
}

// Evaluate samples once and drains when hysteresis and cooldown allow.
// Returns true when a drain completed.
func (c *autoDrainController) Evaluate() bool {
	if c == nil || !c.cfg.Enabled || c.draining.Load() {
		return false
	}
	h, ok := c.sample()
	if !ok || !c.validHealth(h) {
		c.mu.Lock()
		c.streak = 0
		c.mu.Unlock()
		return false
	}
	if !c.recordSample(h, c.thresholdReason(h)) {
		return false
	}
	c.mu.Lock()
	reason := c.lastReason
	c.mu.Unlock()
	return c.performDrain(reason)
}

// recordSample updates hysteresis/cooldown state and reports whether a drain
// is allowed now.
func (c *autoDrainController) recordSample(h autoDrainHealth, reason string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastHealth = h
	if reason == "" {
		c.streak = 0
		return false
	}
	c.streak++
	if c.streak < c.cfg.SustainSamples {
		return false
	}
	now := c.now()
	if c.cfg.CooldownSeconds > 0 && !c.lastAbort.IsZero() && now.Sub(c.lastAbort) < time.Duration(c.cfg.CooldownSeconds)*time.Second {
		return false
	}
	c.lastReason = reason
	return true
}

func (c *autoDrainController) performDrain(reason string) bool {
	c.mu.Lock()
	streak := c.streak
	c.mu.Unlock()
	c.draining.Store(true)
	c.triggered.Add(1)
	if c.metrics != nil {
		c.metrics.IncAutoDrainTriggers()
	}
	if c.markDrained != nil {
		c.markDrained(true)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.cfg.TimeoutSeconds)*time.Second)
	defer cancel()
	var err error
	if c.migrate != nil {
		err = c.migrate(ctx)
	}
	if err != nil {
		c.abortDrain(reason, err)
		return false
	}
	c.completed.Add(1)
	if c.metrics != nil {
		c.metrics.IncAutoDrainCompleted()
	}
	log.Printf("AUDIT: self-drain completed after %d unhealthy sample(s): %s", streak, reason)
	if c.onComplete != nil {
		c.onComplete()
	}
	return true
}

func (c *autoDrainController) abortDrain(reason string, err error) {
	c.draining.Store(false)
	c.aborted.Add(1)
	if c.metrics != nil {
		c.metrics.IncAutoDrainAborts()
	}
	if c.markDrained != nil {
		c.markDrained(false)
	}
	c.mu.Lock()
	c.lastAbort = c.now()
	c.mu.Unlock()
	log.Printf("AUDIT: self-drain aborted (fail-safe): reason=%s err=%v (errno=%d)", reason, common.SanitizeLog(err.Error()), syscall.EIO)
}

// Run samples on interval until ctx is cancelled or a drain completes.
func (c *autoDrainController) Run(ctx context.Context) {
	if c == nil || !c.cfg.Enabled {
		return
	}
	interval := time.Duration(c.cfg.IntervalSeconds) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if c.Evaluate() {
				return
			}
		}
	}
}

func (c *autoDrainController) Status() AutoDrainStatus {
	if c == nil {
		return AutoDrainStatus{}
	}
	c.mu.Lock()
	st := AutoDrainStatus{
		Enabled: c.cfg.Enabled, Draining: c.draining.Load(),
		Triggered: c.triggered.Load(), Completed: c.completed.Load(), Aborted: c.aborted.Load(),
		ConsecutiveUnhealthy: c.streak, LastReason: c.lastReason,
		DiskPercent: c.lastHealth.DiskPercent, MemoryPercent: c.lastHealth.MemoryPercent,
		Goroutines: c.lastHealth.Goroutines, ReadLatencyMs: c.lastHealth.ReadLatencyMs,
		SustainSamples: c.cfg.SustainSamples, CooldownSeconds: c.cfg.CooldownSeconds,
		TimeoutSeconds: c.cfg.TimeoutSeconds,
	}
	c.mu.Unlock()
	return st
}

// newAutoDrainSampler builds the default bounded sampler for the daemon.
func newAutoDrainSampler(store storage.Store, mc *MetricsCollector) func() (autoDrainHealth, bool) {
	return func() (autoDrainHealth, bool) {
		h := autoDrainHealth{Goroutines: runtime.NumGoroutine()}
		if cs, ok := store.(*storage.CASStore); ok {
			used, free, err := cs.GetDiskUsage()
			if err != nil {
				return autoDrainHealth{}, false
			}
			if total := used + free; total > 0 {
				h.DiskPercent = float64(used) * 100 / float64(total)
			}
		}
		_, mem := metrics.HostPressure(&metrics.RealSystemMetrics{})
		h.MemoryPercent = mem
		if mc != nil {
			h.ReadLatencyMs = mc.AverageRequestLatencyMs()
		}
		return h, true
	}
}
