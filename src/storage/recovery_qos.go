package storage

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/alsotoes/momo/src/common"
)

// RecoveryClass identifies background work classes sharing the QoS budget (#1439).
type RecoveryClass string

const (
	RecoveryScrub     RecoveryClass = "scrub"
	RecoveryRebuild   RecoveryClass = "rebuild"
	RecoveryRebalance RecoveryClass = "rebalance"
	RecoveryEC        RecoveryClass = "ec"
)

// RecoveryQoS is the shared bounded background I/O scheduler (#1439). Zero
// rates/concurrency mean unlimited; disabled (default) preserves historical
// behavior. Foreground pressure (high latency or disk) pauses work with
// hysteresis; Waits are cancellation-aware and never spawn goroutines.
type RecoveryQoS struct {
	cfg common.ConfigurationRecoveryQoS

	mu          sync.Mutex
	buckets     map[RecoveryClass]*qosBucket
	byteBuckets map[RecoveryClass]*qosBucket
	paused      bool
	pauseLat    float64
	lastDisk    float64
	sem         chan struct{}

	waits      atomic.Uint64
	bytes      atomic.Uint64
	throttled  atomic.Uint64
	pauseCount atomic.Uint64
	active     atomic.Int64
}

type qosBucket struct {
	rate   float64 // tokens (ops or bytes) per second; 0 unlimited
	burst  float64
	tokens float64
	last   time.Time
}

func newQoSBucket(rate float64) *qosBucket {
	if rate <= 0 {
		return nil
	}
	burst := rate
	if burst < 1 {
		burst = 1
	}
	return &qosBucket{rate: rate, burst: burst, tokens: burst, last: time.Now()}
}

func (b *qosBucket) wait(ctx context.Context, done <-chan struct{}, n float64) error {
	if b == nil || n <= 0 {
		return nil
	}
	for n > 0 {
		chunk := n
		if chunk > b.burst {
			chunk = b.burst
		}
		if err := b.waitChunk(ctx, done, chunk); err != nil {
			return err
		}
		n -= chunk
	}
	return nil
}

func (b *qosBucket) waitChunk(ctx context.Context, done <-chan struct{}, n float64) error {
	for {
		now := time.Now()
		b.tokens += now.Sub(b.last).Seconds() * b.rate
		if b.tokens > b.burst {
			b.tokens = b.burst
		}
		b.last = now
		if b.tokens >= n {
			b.tokens -= n
			return nil
		}
		deficit := n - b.tokens
		wait := time.Duration(deficit / b.rate * float64(time.Second))
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-done:
			timer.Stop()
			return context.Canceled
		case <-timer.C:
		}
	}
}

// newRecoveryQoS builds a scheduler; nil when disabled or invalid.
func newRecoveryQoS(cfg common.ConfigurationRecoveryQoS) (*RecoveryQoS, error) {
	if !cfg.Enabled {
		return nil, nil
	}
	if cfg.ScrubBytesPerSec < 0 || cfg.ScrubOpsPerSec < 0 || cfg.RebuildBytesPerSec < 0 ||
		cfg.RebuildOpsPerSec < 0 || cfg.RebalanceBytesPerSec < 0 || cfg.RebalanceOpsPerSec < 0 || cfg.MaxConcurrency < 0 || cfg.DiskPausePercent < 0 ||
		cfg.DiskPausePercent > 100 || cfg.PauseLatencyMs < 0 || cfg.ResumeLatencyMs < 0 ||
		cfg.ResumeLatencyMs > cfg.PauseLatencyMs {
		return nil, fmt.Errorf("invalid recovery_qos bounds: %w", syscall.EINVAL)
	}
	q := &RecoveryQoS{cfg: cfg, buckets: map[RecoveryClass]*qosBucket{}, byteBuckets: map[RecoveryClass]*qosBucket{}}
	q.buckets[RecoveryScrub] = newQoSBucket(cfg.ScrubOpsPerSec)
	q.buckets[RecoveryRebuild] = newQoSBucket(cfg.RebuildOpsPerSec)
	q.buckets[RecoveryRebalance] = newQoSBucket(cfg.RebalanceOpsPerSec)
	q.byteBuckets[RecoveryScrub] = newQoSBucket(cfg.ScrubBytesPerSec)
	q.byteBuckets[RecoveryRebuild] = newQoSBucket(cfg.RebuildBytesPerSec)
	q.byteBuckets[RecoveryRebalance] = newQoSBucket(cfg.RebalanceBytesPerSec)
	if cfg.MaxConcurrency > 0 {
		q.sem = make(chan struct{}, cfg.MaxConcurrency)
	}
	return q, nil
}

// ObserveForeground updates the hysteresis state from a foreground sample.
// High disk/latency pauses background work; only lower levels resume it.
func (q *RecoveryQoS) ObserveForeground(latencyMs, diskPercent float64) {
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.pauseLat = latencyMs
	q.lastDisk = diskPercent
	high := (q.cfg.DiskPausePercent > 0 && diskPercent >= q.cfg.DiskPausePercent) ||
		(q.cfg.PauseLatencyMs > 0 && latencyMs >= q.cfg.PauseLatencyMs)
	if high && !q.paused {
		q.paused = true
		q.pauseCount.Add(1)
		return
	}
	diskOK := q.cfg.DiskPausePercent == 0 || diskPercent < q.cfg.DiskPausePercent
	if q.paused && diskOK && latencyMs <= q.cfg.ResumeLatencyMs {
		q.paused = false
	}
}

// writtenBytesWait is a helper for byte-rate classes; rates not configured
// for a class are unlimited.
func (q *RecoveryQoS) Wait(ctx context.Context, class RecoveryClass, ops, bytes int64) error {
	return q.WaitDone(ctx, nil, class, ops, bytes)
}

// WaitDone is Wait with an extra cancellation channel (store shutdown).
func (q *RecoveryQoS) WaitDone(ctx context.Context, done <-chan struct{}, class RecoveryClass, ops, bytes int64) error {
	if q == nil {
		return nil
	}
	select {
	case <-done:
		return context.Canceled
	default:
	}
	q.waits.Add(1)
	q.bytes.Add(uint64(bytes))
	if err := q.waitWhilePaused(ctx, done); err != nil {
		return err
	}
	q.mu.Lock()
	bucket := q.buckets[class]
	byteBucket := q.byteBuckets[class]
	q.mu.Unlock()
	if bucket != nil {
		if err := bucket.wait(ctx, done, float64(ops)); err != nil {
			return err
		}
	}
	if byteBucket != nil && bytes > 0 {
		return byteBucket.wait(ctx, done, float64(bytes))
	}
	return nil
}

func (q *RecoveryQoS) waitWhilePaused(ctx context.Context, done <-chan struct{}) error {
	for {
		q.mu.Lock()
		paused := q.paused
		q.mu.Unlock()
		if !paused {
			return nil
		}
		q.throttled.Add(1)
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-done:
			timer.Stop()
			return context.Canceled
		case <-timer.C:
		}
	}
}

// Acquire acquires a concurrency slot (or no-op when unlimited).
func (q *RecoveryQoS) Acquire(ctx context.Context) (func(), error) {
	return q.AcquireDone(ctx, nil)
}

// AcquireDone is Acquire with an extra cancellation channel.
func (q *RecoveryQoS) AcquireDone(ctx context.Context, done <-chan struct{}) (func(), error) {
	if q == nil || q.sem == nil {
		return func() { /* unlimited: no slot to release */ }, nil
	}
	select {
	case <-done:
		return nil, context.Canceled
	default:
	}
	select {
	case q.sem <- struct{}{}:
		q.active.Add(1)
		var once sync.Once
		return func() {
			once.Do(func() {
				q.active.Add(-1)
				<-q.sem
			})
		}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-done:
		return nil, context.Canceled
	}
}

// RecoveryQoSStats is the bounded health/metrics snapshot (#1439).
type RecoveryQoSStats struct {
	Enabled         bool    `json:"enabled"`
	Paused          bool    `json:"paused"`
	PauseCount      uint64  `json:"pause_count"`
	Waits           uint64  `json:"waits"`
	Bytes           uint64  `json:"bytes"`
	Throttled       uint64  `json:"throttled"`
	Active          int64   `json:"active"`
	MaxConcurrency  int     `json:"max_concurrency"`
	LastLatencyMs   float64 `json:"last_latency_ms"`
	LastDiskPercent float64 `json:"last_disk_percent"`
}

func (q *RecoveryQoS) Stats() RecoveryQoSStats {
	if q == nil {
		return RecoveryQoSStats{}
	}
	q.mu.Lock()
	paused, lat, disk := q.paused, q.pauseLat, q.lastDisk
	q.mu.Unlock()
	return RecoveryQoSStats{
		Enabled: true, Paused: paused, PauseCount: q.pauseCount.Load(),
		Waits: q.waits.Load(), Bytes: q.bytes.Load(), Throttled: q.throttled.Load(),
		Active: q.active.Load(), MaxConcurrency: q.cfg.MaxConcurrency,
		LastLatencyMs: lat, LastDiskPercent: disk,
	}
}

// EnableRecoveryQoS arms the shared scheduler on CASStore (#1439).
func (s *CASStore) EnableRecoveryQoS(cfg common.ConfigurationRecoveryQoS) error {
	q, err := newRecoveryQoS(cfg)
	if err != nil {
		return err
	}
	s.recoveryQoS.Store(q)
	return nil
}

// RecoveryQoS returns the armed scheduler (nil when disabled).
func (s *CASStore) RecoveryQoS() *RecoveryQoS {
	return s.recoveryQoS.Load()
}
