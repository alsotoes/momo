package storage

import (
	"bytes"
	"context"
	"errors"
	"syscall"
	"testing"
	"time"

	"github.com/alsotoes/momo/src/common"
)

func TestRecoveryQoSDisabledAndLimits(t *testing.T) {
	if q, err := newRecoveryQoS(common.ConfigurationRecoveryQoS{}); err != nil || q != nil {
		t.Fatalf("disabled: q=%v err=%v", q, err)
	}
	if _, err := newRecoveryQoS(common.ConfigurationRecoveryQoS{Enabled: true, ScrubOpsPerSec: -1}); err == nil || !errors.Is(err, syscall.EINVAL) {
		t.Fatalf("negative rate err=%v", err)
	}
	cfg := common.ConfigurationRecoveryQoS{Enabled: true, ScrubOpsPerSec: 20, MaxConcurrency: 1, PauseLatencyMs: 100, ResumeLatencyMs: 50, DiskPausePercent: 90}
	q, err := newRecoveryQoS(cfg)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	start := time.Now()
	if err := q.Wait(context.Background(), RecoveryScrub, 21, 0); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if time.Since(start) < 50*time.Millisecond {
		t.Fatalf("rate limited wait too fast: %v", time.Since(start))
	}
	rel, err := q.Acquire(context.Background())
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := q.Acquire(ctx); err == nil {
		t.Fatal("cancelled acquire should fail")
	}
	rel()
	st := q.Stats()
	if !st.Enabled || st.Waits != 1 || st.MaxConcurrency != 1 {
		t.Fatalf("stats: %+v", st)
	}
}

func TestRecoveryQoSPauseHysteresisAndStats(t *testing.T) {
	q, err := newRecoveryQoS(common.ConfigurationRecoveryQoS{Enabled: true, PauseLatencyMs: 100, ResumeLatencyMs: 50, DiskPausePercent: 90})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	q.ObserveForeground(120, 10)
	if !q.Stats().Paused {
		t.Fatal("high latency must pause")
	}
	q.ObserveForeground(70, 10) // between resume and pause: still paused (hysteresis)
	if !q.Stats().Paused {
		t.Fatal("hysteresis must keep paused between thresholds")
	}
	q.ObserveForeground(40, 10)
	if q.Stats().Paused {
		t.Fatal("low latency must resume")
	}
	// Disabled disk threshold (0) must not prevent resume.
	q2, _ := newRecoveryQoS(common.ConfigurationRecoveryQoS{Enabled: true, PauseLatencyMs: 100, ResumeLatencyMs: 50})
	q2.ObserveForeground(120, 0)
	q2.ObserveForeground(40, 0)
	if q2.Stats().Paused {
		t.Fatal("disabled disk threshold must allow resume")
	}
	q.ObserveForeground(10, 95)
	if !q.Stats().Paused {
		t.Fatal("high disk must pause")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	if err := q.Wait(ctx, RecoveryScrub, 1, 0); err == nil {
		t.Fatal("wait under pause should time out")
	}
	if st := q.Stats(); st.Throttled == 0 || st.PauseCount == 0 {
		t.Fatalf("pause counters missing: %+v", st)
	}
	var nilQ *RecoveryQoS
	if nilQ.Stats().Enabled || nilQ.Wait(context.Background(), RecoveryScrub, 1, 0) != nil {
		t.Fatal("nil QoS must be inert")
	}
	nilQ.ObserveForeground(1, 1)
}

func TestCASStoreEnableRecoveryQoSAndScrubIntegration(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	if err := s.EnableRecoveryQoS(common.ConfigurationRecoveryQoS{Enabled: true, ScrubOpsPerSec: 1000, MaxConcurrency: 1}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if s.RecoveryQoS() == nil {
		t.Fatal("RecoveryQoS should be armed")
	}
	payload := []byte("scrub-qos")
	h := common.HashBytes(payload)
	if err := s.Put("obj", h, int64(len(payload)), "", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := s.runScrub(); err != nil {
		t.Fatalf("runScrub: %v", err)
	}
	if st := s.RecoveryQoS().Stats(); st.Waits == 0 {
		t.Fatalf("scrub did not use QoS: %+v", st)
	}
	if err := s.EnableRecoveryQoS(common.ConfigurationRecoveryQoS{Enabled: true, ScrubOpsPerSec: -1}); err == nil {
		t.Fatal("invalid QoS config must fail")
	}
}

func TestCASStoreCloseCancelsPausedQoSWait(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	payload := []byte("close-paused")
	h := common.HashBytes(payload)
	if err := s.Put("obj", h, int64(len(payload)), "", bytes.NewReader(payload)); err != nil {
		t.Fatalf("put: %v", err)
	}
	if err := s.EnableRecoveryQoS(common.ConfigurationRecoveryQoS{Enabled: true, PauseLatencyMs: 10, ResumeLatencyMs: 5}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	s.RecoveryQoS().ObserveForeground(100, 0) // pause forever
	s.StartScrub(ScrubConfig{Interval: time.Millisecond})
	time.Sleep(20 * time.Millisecond)
	done := make(chan struct{})
	go func() {
		_ = s.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Close hung while QoS paused")
	}
}

func TestRecoveryQoSWaitDoneAndAcquireDoneCancel(t *testing.T) {
	q, err := newRecoveryQoS(common.ConfigurationRecoveryQoS{Enabled: true, PauseLatencyMs: 10, ResumeLatencyMs: 5, MaxConcurrency: 1})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	q.ObserveForeground(100, 0)
	done := make(chan struct{})
	close(done)
	if err := q.WaitDone(context.Background(), done, RecoveryScrub, 1, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("WaitDone err=%v want Canceled", err)
	}
	q.ObserveForeground(0, 0)
	if _, err := q.AcquireDone(context.Background(), done); !errors.Is(err, context.Canceled) {
		t.Fatalf("closed done AcquireDone err=%v want Canceled", err)
	}
	rel, err := q.Acquire(context.Background())
	if err != nil || rel == nil {
		t.Fatalf("acquire: %v", err)
	}
	rel()
	// Fill slot then cancel a second acquire.
	rel2, err := q.Acquire(context.Background())
	if err != nil {
		t.Fatalf("acquire2: %v", err)
	}
	if _, err := q.AcquireDone(context.Background(), done); !errors.Is(err, context.Canceled) {
		t.Fatalf("blocked AcquireDone err=%v want Canceled", err)
	}
	rel2()
	// Bucket wait done cancellation.
	if q3, err := newRecoveryQoS(common.ConfigurationRecoveryQoS{Enabled: true, ScrubOpsPerSec: 0.5}); err != nil || q3 == nil {
		t.Fatalf("fractional rate newQoSBucket branch: q=%v err=%v", q3, err)
	}
	q2, _ := newRecoveryQoS(common.ConfigurationRecoveryQoS{Enabled: true, ScrubOpsPerSec: 1})
	if err := q2.WaitDone(context.Background(), done, RecoveryScrub, 2, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("bucket WaitDone err=%v want Canceled", err)
	}
}

func TestRecoveryQoSStoreCloseChCancelsBackgroundHelpers(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	if err := s.EnableRecoveryQoS(common.ConfigurationRecoveryQoS{Enabled: true, PauseLatencyMs: 10, ResumeLatencyMs: 5}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	s.RecoveryQoS().ObserveForeground(100, 0)
	_ = s.Close()
	if _, ok := <-s.closeCh; ok {
		t.Fatal("closeCh must be closed")
	}
	canceled, _, err := s.scrubWithQoS("h")
	if err != nil || !canceled {
		t.Fatalf("scrubWithQoS after close = canceled=%v err=%v", canceled, err)
	}
	if _, err := s.rebuildQoSAcquire("h"); !errors.Is(err, context.Canceled) {
		t.Fatalf("rebuildQoSAcquire after close err=%v", err)
	}
}

func TestRecoveryQoSAcquireSuccessAndContextCancel(t *testing.T) {
	s, err := NewCASStore(t.TempDir())
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	defer func() { _ = s.Close() }()
	if err := s.EnableRecoveryQoS(common.ConfigurationRecoveryQoS{Enabled: true, RebuildOpsPerSec: 1000}); err != nil {
		t.Fatalf("enable: %v", err)
	}
	rel, err := s.rebuildQoSAcquire("h")
	if err != nil || rel == nil {
		t.Fatalf("rebuildQoSAcquire success path: %v", err)
	}
	rel()
	// Context timeout while throttled.
	q, _ := newRecoveryQoS(common.ConfigurationRecoveryQoS{Enabled: true, ScrubOpsPerSec: 1})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := q.WaitDone(ctx, nil, RecoveryScrub, 2, 0); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitDone timeout err=%v", err)
	}
	// Context cancel while acquiring a full slot.
	q2, _ := newRecoveryQoS(common.ConfigurationRecoveryQoS{Enabled: true, MaxConcurrency: 1})
	held, err := q2.Acquire(context.Background())
	if err != nil {
		t.Fatalf("hold: %v", err)
	}
	ctx2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if _, err := q2.AcquireDone(ctx2, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("AcquireDone ctx cancel err=%v", err)
	}
	held()
}
